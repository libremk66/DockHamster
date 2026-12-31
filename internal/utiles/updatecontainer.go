package utiles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/docker/docker/api/types/container"
	dockerMsgType "github.com/docker/docker/pkg/jsonmessage"
	"github.com/libremk66/DockHamster/internal/notify"
	"github.com/libremk66/DockHamster/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
	"io"
	"strings"
	"time"
)

// UpdateOptions 更新行为选项
type UpdateOptions struct {
	SkipPull        bool // 跳过拉取（批量更新中同一镜像已由调用方统一拉取）
	DelOldContainer bool // 更新完成后删除旧容器（false=保留改名后的旧容器）
	DeleteOldImage  bool // 兼容旧调用：true 等价于 OldImagePolicy="clean"
	// 旧镜像处置策略：clean=安全清理 / snapshot=打快照保留 / keep=不处理（空则回退 DeleteOldImage）
	OldImagePolicy string
	// 快照参数（仅策略为 snapshot 时使用）
	SnapshotOptions SnapshotOptions
	// Trigger 触发来源（「任务」页展示用）：container | autoupdate | group | rollback
	Trigger string
}

// UpdateContainer 更新单个容器（UI「更新」按钮与回滚共用入口）
func UpdateContainer(serviceContext *svc.ServiceContext, id string, name string, imageNameAndTag string, opts UpdateOptions, taskID string) error {
	_, err := updateContainerCore(serviceContext, id, name, imageNameAndTag, opts, taskID)
	return err
}

// resolvePolicy 归一化策略：显式策略优先，否则回退旧布尔
func (o UpdateOptions) resolvePolicy() string {
	switch o.OldImagePolicy {
	case "clean", "snapshot", "keep":
		return o.OldImagePolicy
	}
	if o.DeleteOldImage {
		return "clean"
	}
	return "keep"
}

// updateContainerCore 更新容器；返回旧镜像处置结果（是否清理 / 快照引用）。
func updateContainerCore(serviceContext *svc.ServiceContext, id string, name string, imageNameAndTag string, opts UpdateOptions, taskID string) (OldImageOutcome, error) {
	ctx := context.Background()
	// 手动（容器页）更新的结果通知：开关默认关；批次触发（自动/整组）由运行简报统一覆盖，这里不发
	defer notifyManualUpdateResult(serviceContext, taskID, name, opts.Trigger)
	// 兜底校验：裸镜像 ID 不能作为拉取目标（自动/整组/回滚路径也走这里）
	if opts.Trigger != "rollback" { // 回滚用的是本地已有镜像的引用，跳过校验
		if normalized, verr := ValidateUpdateImageRef(imageNameAndTag); verr != nil {
			serviceContext.UpdateProgress(taskID, svc.TaskProgress{
				TaskID: taskID, Name: name, Percentage: 0,
				Message: "镜像名无效", DetailMsg: verr.Error(), IsDone: true, Failed: true,
			})
			return OldImageOutcome{}, verr
		} else {
			imageNameAndTag = normalized
		}
	}
	// 「任务」页元数据：类型=更新，来源=触发入口（容器页/自动更新/整组/回滚）
	serviceContext.InitTask(taskID, name, "update", opts.Trigger)
	serviceContext.UpdateProgress(taskID, svc.TaskProgress{
		TaskID:     taskID,
		Percentage: 0,
		Name:       name,
		Message:    "正在连接Docker",
		DetailMsg:  "正在连接Docker",
		IsDone:     false,
	})
	var oldTaskProgress, result = serviceContext.GetProgress(taskID)
	if !result {
		oldTaskProgress = svc.TaskProgress{
			Percentage: 0,
			Name:       "",
			Message:    "",
			DetailMsg:  "",
			IsDone:     false,
		}
	}
	timeout := 10
	signal := "SIGINT"

	serviceContext.UpdateProgress(taskID, oldTaskProgress)
	// 心跳：每 2 秒刷新一次耗时，长阶段不会"看起来卡死"
	hbStop := make(chan struct{})
	defer close(hbStop)
	go progressHeartbeat(serviceContext, taskID, hbStop)
	serviceContext.DockerClient.NegotiateAPIVersion(ctx)
	// 更新期间旧容器会被停止/改名，让守护模块暂时静默
	NoteMaintenance(serviceContext, name, 15*time.Minute)

	// compose 管理的容器走 compose 通道重建（保持 labels/配置一致，避免配置漂移）。
	// 例外：面板侧 compose 环境不可用（未装 compose 命令 / compose 文件未挂载）→
	// 回退 API 重建通道，但**显式提示**（不静默：用户可据此补挂载以恢复 compose 通道）。
	// compose up 真正执行失败（拉取失败/重建失败）仍按错误返回，不回退。
	// 旧镜像处置（clean/snapshot/keep）由 compose 通道内部完成并返回结果。
	if meta, mErr := ComposeMetaOfContainer(serviceContext, id); mErr == nil && meta.IsManaged {
		logx.Infof("容器 %s 由 compose 管理（%s），分流到 compose 更新通道", name, meta.UpdateRef())
		outcome, cerr := UpdateContainerViaCompose(serviceContext, meta, imageNameAndTag, opts.SkipPull, opts, taskID)
		if cerr == nil || !errors.Is(cerr, ErrComposeUnavailable) {
			return outcome, cerr
		}
		logx.Infof("容器 %s compose 通道不可用（%v），回退 API 重建", name, cerr)
		oldTaskProgress.Message = "compose 环境不可用，已回退 API 重建"
		oldTaskProgress.DetailMsg = cerr.Error()
		oldTaskProgress.Percentage = 5
		oldTaskProgress.IsDone = false
		serviceContext.UpdateProgress(taskID, oldTaskProgress)
	}

	if !opts.SkipPull {
		oldTaskProgress.Message = "正在拉取新镜像"
		oldTaskProgress.Percentage = 5
		oldTaskProgress.DetailMsg = "正在拉取新镜像"
		serviceContext.UpdateProgress(taskID, oldTaskProgress)
		// 配置了默认加速源时走加速源拉取（失败自动回退直连）
		if err := PullImageForUpdate(serviceContext, taskID, imageNameAndTag); err != nil {
			oldTaskProgress.Message = "拉取镜像失败"
			oldTaskProgress.DetailMsg = FriendlyDaemonError(err).Error()
			oldTaskProgress.IsDone = true
			oldTaskProgress.Failed = true
			serviceContext.UpdateProgress(taskID, oldTaskProgress)
			logx.Errorf("Failed to pull image: %s", err)
			return OldImageOutcome{}, FriendlyDaemonError(err)
		}
	}
	oldTaskProgress, result = serviceContext.GetProgress(taskID)
	if !result {
		oldTaskProgress = svc.TaskProgress{
			Percentage: 0,
			Name:       "",
			Message:    "",
			DetailMsg:  "",
			IsDone:     false,
		}
	}
	if opts.SkipPull {
		oldTaskProgress.Message = "跳过拉取（同镜像已统一下载）"
		oldTaskProgress.DetailMsg = "跳过拉取（同镜像已统一下载）"
	} else {
		oldTaskProgress.Message = "拉取镜像成功"
		oldTaskProgress.DetailMsg = "拉取镜像成功"
	}
	oldTaskProgress.Percentage = 60
	serviceContext.UpdateProgress(taskID, oldTaskProgress)

	// 停止前先取一次容器信息：保留原始配置、镜像 ID 与运行状态
	inspectedContainer, err := serviceContext.DockerClient.ContainerInspect(ctx, id)
	if err != nil {
		oldTaskProgress.Message = "获取容器信息失败"
		oldTaskProgress.DetailMsg = FriendlyDaemonError(err).Error()
		oldTaskProgress.IsDone = true
		oldTaskProgress.Failed = true
		serviceContext.UpdateProgress(taskID, oldTaskProgress)
		logx.Error("获取容器信息失败" + err.Error())
		return OldImageOutcome{}, FriendlyDaemonError(err)
	}
	oldImageID := inspectedContainer.Image
	wasRunning := inspectedContainer.State != nil && inspectedContainer.State.Running
	oldRestartPolicy := inspectedContainer.HostConfig.RestartPolicy
	restoreOldRestartPolicy := func() {
		if oldRestartPolicy.IsNone() {
			return
		}
		if _, uerr := serviceContext.DockerClient.ContainerUpdate(ctx, id, container.UpdateConfig{
			RestartPolicy: oldRestartPolicy,
		}); uerr != nil {
			logx.Errorf("更新 %s：恢复旧容器重启策略失败: %v", name, uerr)
		}
	}
	// 先禁用重启再 stop：否则 restart=always 的旧容器可能在更新窗口内被再次拉起，
	// 除了导致后面的删除失败，还可能抢占新容器的端口。回滚/中止时会恢复原策略。
	if wasRunning && !oldRestartPolicy.IsNone() {
		if _, uerr := serviceContext.DockerClient.ContainerUpdate(ctx, id, container.UpdateConfig{
			RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled},
		}); uerr != nil {
			logx.Errorf("更新 %s：更新前禁用旧容器重启策略失败（删除阶段会再兜底）: %v", name, uerr)
		}
	}

	oldTaskProgress.Percentage = 62
	oldTaskProgress.Message = "正在停止容器"
	oldTaskProgress.DetailMsg = "正在停止容器"
	serviceContext.UpdateProgress(taskID, oldTaskProgress)
	stopOptions := container.StopOptions{
		Signal:  signal,
		Timeout: &timeout,
	}
	err = serviceContext.DockerClient.ContainerStop(context.Background(), id, stopOptions)
	if err != nil {
		restoreOldRestartPolicy()
		oldTaskProgress.Message = "停止容器失败"
		oldTaskProgress.DetailMsg = FriendlyDaemonError(err).Error()
		oldTaskProgress.IsDone = true
		oldTaskProgress.Failed = true
		serviceContext.UpdateProgress(taskID, oldTaskProgress)
		return OldImageOutcome{}, FriendlyDaemonError(err)
	}
	oldTaskProgress.Message = "容器停止成功"
	oldTaskProgress.DetailMsg = "容器停止成功"

	oldTaskProgress.Percentage = 66
	serviceContext.UpdateProgress(taskID, oldTaskProgress)
	oldTaskProgress.Message = "正在重命名旧容器"
	oldTaskProgress.DetailMsg = "正在重命名旧容器"
	serviceContext.UpdateProgress(taskID, oldTaskProgress)
	currentDate := time.Now().Format("2006-01-02-15-04-05")
	backupName := name + "-" + currentDate
	// 旧容器改名后是一个「新名字」，原名字的 15 分钟静默覆盖不到它；
	// 在改名/停止的窗口内先给备份名也登记静默（守护的下一次巡检可能在
	// 新容器启动前就扫到它）。
	NoteMaintenance(serviceContext, backupName, 15*time.Minute)
	err = serviceContext.DockerClient.ContainerRename(context.Background(), id, backupName)
	if err != nil {
		restoreOldRestartPolicy()
		oldTaskProgress.Message = "重命名旧容器失败"
		oldTaskProgress.DetailMsg = FriendlyDaemonError(err).Error()
		oldTaskProgress.IsDone = true
		oldTaskProgress.Failed = true
		serviceContext.UpdateProgress(taskID, oldTaskProgress)
		return OldImageOutcome{}, FriendlyDaemonError(err)
	}
	oldTaskProgress.Message = "重命名旧容器成功"
	oldTaskProgress.DetailMsg = "重命名旧容器成功"
	oldTaskProgress.Percentage = 70
	serviceContext.UpdateProgress(taskID, oldTaskProgress)
	oldTaskProgress.Message = "正在创建新容器"
	oldTaskProgress.DetailMsg = "正在创建新容器"
	serviceContext.UpdateProgress(taskID, oldTaskProgress)
	// 回滚：新旧替换阶段任何失败都恢复旧容器（改名备份 → 原样启动）
	rollback := func(reason string) error {
		restoreOldRestartPolicy()
		rbErr := RollbackUpdate(serviceContext, name, id, name, wasRunning)
		msg := "更新失败：" + reason + "，已回滚旧容器"
		if rbErr != nil {
			msg = fmt.Sprintf("更新失败：%s；回滚也失败(%v)，请手动处理（旧容器名 %s）", reason, rbErr, backupName)
		}
		oldTaskProgress.Message = msg
		oldTaskProgress.DetailMsg = msg
		oldTaskProgress.IsDone = true
		oldTaskProgress.Failed = true
		serviceContext.UpdateProgress(taskID, oldTaskProgress)
		logx.Errorf("更新 %s 失败并回滚: %s", name, reason)
		return fmt.Errorf("%s", msg)
	}
	inspectedContainer.Config.Hostname = ""
	inspectedContainer.Config.Image = imageNameAndTag
	inspectedContainer.Image = imageNameAndTag
	config := inspectedContainer.Config
	hostConfig := inspectedContainer.HostConfig
	// 网络配置只带"用户设置过的部分"：整块照抄会把运行时回填的每网络 MacAddress 也带上，
	// 老 daemon（如群晖 Docker 24.0.x / API 1.43）会直接拒绝创建（见 networking.go）
	networkingConfig := NetworkingConfigForRecreate(serviceContext.DockerClient, inspectedContainer)
	containerName := name
	_, err = serviceContext.DockerClient.ContainerCreate(ctx, config, hostConfig, networkingConfig, nil, containerName)
	if err != nil {
		return OldImageOutcome{}, rollback("创建新容器失败: " + FriendlyDaemonError(err).Error())
	}
	oldTaskProgress.Message = "创建新容器成功"
	oldTaskProgress.DetailMsg = "创建新容器成功"
	oldTaskProgress.Percentage = 75
	serviceContext.UpdateProgress(taskID, oldTaskProgress)
	oldTaskProgress.Percentage = 82
	serviceContext.UpdateProgress(taskID, oldTaskProgress)
	if wasRunning {
		oldTaskProgress.Message = "正在启动新容器"
		oldTaskProgress.DetailMsg = "正在启动新容器"
		serviceContext.UpdateProgress(taskID, oldTaskProgress)
		err = serviceContext.DockerClient.ContainerStart(context.Background(), containerName, container.StartOptions{
			CheckpointID:  "",
			CheckpointDir: "",
		})
		if err != nil {
			return OldImageOutcome{}, rollback("启动新容器失败: " + FriendlyDaemonError(err).Error())
		}
	} else {
		oldTaskProgress.Message = "容器原为停止状态，保持停止"
		oldTaskProgress.DetailMsg = "容器原为停止状态，保持停止"
		serviceContext.UpdateProgress(taskID, oldTaskProgress)
	}
	// 启动后健康校验：崩溃 / 重启循环 / OOM / unhealthy 则自动回滚旧容器
	if wasRunning {
		oldTaskProgress.Percentage = 85
		oldTaskProgress.Message = "正在校验新容器运行状态"
		oldTaskProgress.DetailMsg = "正在校验新容器运行状态"
		serviceContext.UpdateProgress(taskID, oldTaskProgress)
		healthy, reason := WaitContainerHealthy(serviceContext, containerName, func(msg string) {
			oldTaskProgress.Message = msg
			oldTaskProgress.DetailMsg = msg
			serviceContext.UpdateProgress(taskID, oldTaskProgress)
		})
		if !healthy {
			return OldImageOutcome{}, rollback(reason)
		}
	}
	// 新容器已通过健康校验，旧容器进入备份/清理阶段。
	// 旧容器可能配置 restart=always，或在中途被外部操作重新拉起；直接删除会因
	// "container is running" 失败，残留成新旧双实例（2026-10-25 Emby 实测）。
	// 先关掉重启策略并确认停止；删除时再以 Force 兜底。
	oldTaskProgress.Percentage = 88
	oldTaskProgress.Message = "正在处理旧容器"
	oldTaskProgress.DetailMsg = "正在处理旧容器"
	serviceContext.UpdateProgress(taskID, oldTaskProgress)
	if _, uerr := serviceContext.DockerClient.ContainerUpdate(ctx, id, container.UpdateConfig{
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled},
	}); uerr != nil {
		logx.Errorf("更新 %s：禁用旧容器重启策略失败，继续尝试清理: %v", name, uerr)
	}
	if insp, ierr := serviceContext.DockerClient.ContainerInspect(ctx, id); ierr == nil && insp.State != nil && insp.State.Running {
		if serr := serviceContext.DockerClient.ContainerStop(context.Background(), id, stopOptions); serr != nil {
			logx.Errorf("更新 %s：旧容器再次停止失败，继续尝试强制清理: %v", name, serr)
		}
	}
	if opts.DelOldContainer {
		err = serviceContext.DockerClient.ContainerRemove(context.Background(), id, container.RemoveOptions{Force: true})
		if err != nil {
			oldTaskProgress.Message = "删除旧容器失败"
			oldTaskProgress.DetailMsg = FriendlyDaemonError(err).Error()
			oldTaskProgress.IsDone = true
			oldTaskProgress.Failed = true
			serviceContext.UpdateProgress(taskID, oldTaskProgress)
			return OldImageOutcome{}, FriendlyDaemonError(err)
		}
	}
	// 旧镜像处置：按策略（清理 / 打快照 / 不处理）；失败不影响更新结果
	policy := opts.resolvePolicy()
	outcome := OldImageOutcome{}
	if policy != "keep" {
		newImageID := ""
		if newInspected, ierr := serviceContext.DockerClient.ContainerInspect(ctx, containerName); ierr == nil {
			newImageID = newInspected.Image
		}
		if policy == "snapshot" {
			oldTaskProgress.Message = "正在为旧镜像打快照"
			oldTaskProgress.DetailMsg = "正在为旧镜像打快照"
		} else {
			oldTaskProgress.Message = "正在清理旧镜像"
			oldTaskProgress.DetailMsg = "正在清理旧镜像"
		}
		oldTaskProgress.Percentage = 90
		serviceContext.UpdateProgress(taskID, oldTaskProgress)
		outcome = HandleOldImage(serviceContext, policy, containerName, oldImageID, newImageID, opts.SnapshotOptions)
		if outcome.SnapshotRef != "" {
			logx.Infof("更新 %s：旧镜像已打快照 %s", name, outcome.SnapshotRef)
		}
	}
	oldTaskProgress.Message = "更新成功"
	detail := "更新成功"
	if outcome.SnapshotRef != "" {
		detail = "更新成功 · 已打快照 " + outcome.SnapshotRef
	}
	oldTaskProgress.DetailMsg = detail
	oldTaskProgress.Percentage = 100
	oldTaskProgress.IsDone = true
	serviceContext.UpdateProgress(taskID, oldTaskProgress)
	return outcome, nil
}

// PullImageByRef 仅负责拉取镜像并消费进度流（批量更新时同一镜像只拉一次）
// 配置了默认加速源时同样走加速（无进度展示）
// PullImageByRefForTasks 批量拉取入口：进度同步写到 taskIDs（组内每台可见），
// taskIDs 为空时退化为"只拉取不写进度"。
func PullImageByRefForTasks(serviceContext *svc.ServiceContext, ref string, taskIDs []string) error {
	serviceContext.DockerClient.NegotiateAPIVersion(context.Background())
	return PullImageForTasks(serviceContext, taskIDs, ref)
}

// ---------- 拉取进度（分层聚合 + 速度） ----------

// 拉取阶段在总进度里的映射区间：5% ~ 60%（拉取通常是大头）
const (
	pullPctBase = 5
	pullPctSpan = 0.55
)

// pullProgress 聚合 docker 拉取流的分层进度：
//   - 百分比按各层"已下载/总字节"累计 —— 不再逐层各自 0→100（进度条来回跳的根源）；
//   - 层是陆续登记的（分母会长大），百分比做单调不回退处理；
//   - 速度按 ≥1 秒采样 + 指数平滑，供 UI 显示 MB/s（停滞时能一眼看出是网络问题）。
type pullProgress struct {
	cur       map[string]int64
	total     map[string]int64
	lastBytes int64
	lastAt    time.Time
	speed     float64
	maxPct    float64
}

func newPullProgress() *pullProgress {
	return &pullProgress{cur: map[string]int64{}, total: map[string]int64{}}
}

// feed 吸收一条拉取流消息 →（整体百分比 0-100，细节文案）；无总量信息时返回状态文本
func (p *pullProgress) feed(msg dockerMsgType.JSONMessage) (float64, string) {
	if id := msg.ID; id != "" {
		if msg.Progress != nil && msg.Progress.Total > 0 {
			p.total[id] = msg.Progress.Total
			if c := msg.Progress.Current; c > 0 {
				p.cur[id] = c
			}
		}
		switch msg.Status {
		case "Pull complete", "Download complete", "Already exists":
			if t, ok := p.total[id]; ok {
				p.cur[id] = t
			}
		}
	}
	var sumCur, sumTotal int64
	for id, t := range p.total {
		sumTotal += t
		if c := p.cur[id]; c > 0 {
			sumCur += c
		}
	}

	// 速度采样：≥1s 一次；分母变大导致 sumCur 回退时不计负速度
	now := time.Now()
	if p.lastAt.IsZero() {
		p.lastAt, p.lastBytes = now, sumCur
	} else if d := now.Sub(p.lastAt); d >= time.Second {
		delta := sumCur - p.lastBytes
		if delta < 0 {
			delta = 0
		}
		inst := float64(delta) / d.Seconds()
		if p.speed == 0 {
			p.speed = inst
		} else {
			p.speed = 0.4*inst + 0.6*p.speed
		}
		p.lastAt, p.lastBytes = now, sumCur
	}

	if sumTotal <= 0 {
		return 0, strings.TrimSpace(msg.Status)
	}
	pct := float64(sumCur) / float64(sumTotal) * 100
	if pct < p.maxPct {
		pct = p.maxPct // 新层登记会拉大分母：百分比只进不退
	} else {
		p.maxPct = pct
	}
	if pct > 100 {
		pct = 100
	}
	detail := fmt.Sprintf("%s / %s", humanBytes(sumCur), humanBytes(sumTotal))
	if p.speed > 0 {
		detail += " · " + humanBytes(int64(p.speed)) + "/s"
	}
	if s := strings.TrimSpace(msg.Status); s != "" && s != "Downloading" {
		detail = s + " · " + detail
	}
	return pct, detail
}

// decodePullResp 消费拉取进度流：聚合后的总进度 + 速度写到 taskIDs 里的每个任务
// （组内多台共用一次拉取时，每台的行都显示同一进度）。
func decodePullResp(reader io.ReadCloser, ctx *svc.ServiceContext, taskIDs []string) (err error) {
	defer func() { _ = reader.Close() }()
	decoder := json.NewDecoder(reader)
	pp := newPullProgress()
	sawSuccess := false
	// 承接外层已设置的阶段文案（如"正在拉取新镜像"）
	stageMsg := "正在拉取镜像"
	for _, id := range taskIDs {
		if p, ok := ctx.GetProgress(id); ok && p.Message != "" {
			stageMsg = p.Message
			break
		}
	}
	write := func(pct int, detail string, done, failed bool, message string) {
		for _, taskID := range taskIDs {
			if taskID == "" {
				continue
			}
			p, ok := ctx.GetProgress(taskID)
			if !ok {
				p = svc.TaskProgress{TaskID: taskID}
			}
			p.TaskID = taskID
			p.Percentage = pct
			if message != "" {
				p.Message = message
			}
			p.DetailMsg = detail
			p.IsDone = done
			p.Failed = failed
			ctx.UpdateProgress(taskID, p)
		}
	}
	fail := func(reason string) error {
		write(25, reason, true, true, "拉取镜像失败")
		return fmt.Errorf("拉取镜像失败: %s", reason)
	}
	for {
		var msg dockerMsgType.JSONMessage
		if err = decoder.Decode(&msg); err != nil {
			if err == io.EOF {
				if !sawSuccess {
					return fail("拉取流提前结束（未收到成功确认）")
				}
				return nil
			}
			logx.Errorf("Failed to decode pull image response: %s", err)
			return fail(err.Error())
		}
		if msg.Error != nil {
			logx.Errorf("Error: %s", msg.Error)
			return fail(msg.Error.Error())
		}
		if pullMessageSucceeded(msg) {
			sawSuccess = true
		}
		pct, detail := pp.feed(msg)
		if detail == "" {
			continue
		}
		write(pullPctBase+int(pct*pullPctSpan), detail, false, false, stageMsg)
	}
}

// progressHeartbeat 每 2 秒刷新 DetailMsg 的耗时后缀，避免长阶段"看起来卡死"
func progressHeartbeat(serviceContext *svc.ServiceContext, taskID string, stop <-chan struct{}) {
	start := time.Now()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			p, ok := serviceContext.GetProgress(taskID)
			if !ok || p.IsDone {
				continue
			}
			base := strings.SplitN(p.DetailMsg, " · ⏱", 2)[0]
			p.DetailMsg = fmt.Sprintf("%s · ⏱%ds", base, int(time.Since(start).Seconds()))
			serviceContext.UpdateProgress(taskID, p)
		}
	}
}

// humanBytes 人类可读的字节数
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%sB", float64(n)/float64(div), "KMGT"[exp:exp+1])
}

// notifyManualUpdateResult 容器页手动更新（trigger=container）完成后的结果简报。
// 开关：设置里的 NotifyOnManualUpdate（默认关闭）。结果取自任务进度记录，成功/失败文案与面板一致。
func notifyManualUpdateResult(serviceContext *svc.ServiceContext, taskID, name, trigger string) {
	if trigger != "container" { // 只覆盖容器页单点更新；自动/整组走运行简报
		return
	}
	settings := serviceContext.AutoUpdate.Get()
	if !settings.NotifyOnManualUpdate {
		return
	}
	p, ok := serviceContext.GetProgress(taskID)
	if !ok {
		return
	}
	failed := p.Failed || strings.Contains(p.Message, "失败")
	title := "🔄 " + HostTag(serviceContext) + "DockHamster 容器更新 · " + time.Now().Format("2006-01-02 15:04")
	var b strings.Builder
	if failed {
		reason := p.DetailMsg
		if reason == "" {
			reason = p.Message
		}
		fmt.Fprintf(&b, "⚠️ %s 更新失败\n%s\n", name, oneLine(reason))
	} else {
		fmt.Fprintf(&b, "✅ %s 更新成功\n", name)
	}
	if d := p.UpdatedAt.Sub(p.StartedAt).Seconds(); d > 0 {
		fmt.Fprintf(&b, "⏱️ 耗时 %.1fs", d)
	}
	for _, res := range notify.Send(settings.Notify, title, b.String()) {
		if res.OK {
			logx.Infof("手动更新结果已发送: %s", res.Channel)
		} else {
			logx.Errorf("手动更新结果发送失败 %s: %s", res.Channel, res.Error)
		}
	}
}
