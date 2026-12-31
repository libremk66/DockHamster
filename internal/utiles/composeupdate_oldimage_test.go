package utiles

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
	"github.com/libremk66/DockHamster/internal/module"
	"github.com/libremk66/DockHamster/internal/svc"
)

// fakeDaemon 是一个最小 Docker Engine HTTP 假服务，只覆盖 compose 更新通道
// 相关的端点（ContainerList / Inspect / ImageList / ImageInspect / ImageTag / ImageRemove），
// 用来验证「旧镜像清理 / 快照策略」在 compose 通道里确实执行（Issue #12）。
type fakeDaemon struct {
	mu         sync.Mutex
	containers map[string]types.ContainerJSON
	list       []types.Container
	images     map[string]types.ImageInspect
	imageList  []image.Summary
	removed    []string
	tagged     []string
}

func newFakeDaemon() *fakeDaemon {
	return &fakeDaemon{
		containers: map[string]types.ContainerJSON{},
		images:     map[string]types.ImageInspect{},
	}
}

func (f *fakeDaemon) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	p := req.URL.Path
	// 去掉 /v1.xx 版本前缀
	if i := strings.Index(p, "/v1."); i == 0 {
		if j := strings.Index(p[4:], "/"); j >= 0 {
			p = p[4+j:]
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case p == "/_ping":
		w.Header().Set("API-Version", "1.43")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	case p == "/containers/json":
		_ = json.NewEncoder(w).Encode(f.list)
	case strings.HasPrefix(p, "/containers/") && strings.HasSuffix(p, "/json"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/containers/"), "/json")
		c, ok := f.containers[id]
		if !ok {
			http.NotFound(w, req)
			return
		}
		_ = json.NewEncoder(w).Encode(c)
	case p == "/images/json":
		_ = json.NewEncoder(w).Encode(f.imageList)
	case strings.HasPrefix(p, "/images/") && strings.HasSuffix(p, "/json"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/images/"), "/json")
		img, ok := f.images[id]
		if !ok {
			http.NotFound(w, req)
			return
		}
		_ = json.NewEncoder(w).Encode(img)
	case strings.HasPrefix(p, "/images/") && strings.HasSuffix(p, "/tag"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/images/"), "/tag")
		q, _ := url.ParseQuery(req.URL.RawQuery)
		ref := q.Get("repo") + ":" + q.Get("tag")
		f.tagged = append(f.tagged, ref)
		if img, ok := f.images[id]; ok {
			img.RepoTags = append(img.RepoTags, ref)
			f.images[id] = img
			for i := range f.imageList {
				if f.imageList[i].ID == id {
					f.imageList[i].RepoTags = append(f.imageList[i].RepoTags, ref)
				}
			}
		}
		w.WriteHeader(http.StatusCreated)
	case req.Method == http.MethodDelete && strings.HasPrefix(p, "/images/"):
		id := strings.TrimPrefix(p, "/images/")
		f.removed = append(f.removed, id)
		for k, img := range f.images {
			if k == id {
				delete(f.images, k)
				continue
			}
			for _, tag := range img.RepoTags {
				if tag == id {
					delete(f.images, k)
				}
			}
		}
		_ = json.NewEncoder(w).Encode([]image.DeleteResponse{{Deleted: id}})
	default:
		http.NotFound(w, req)
	}
}

// newFakeServiceContext 构造一个连到假 daemon 的 ServiceContext
func newFakeServiceContext(t *testing.T, f *fakeDaemon) *svc.ServiceContext {
	t.Helper()
	ts := httptest.NewServer(f)
	t.Cleanup(ts.Close)
	cli, err := client.NewClientWithOpts(client.WithHost(ts.URL))
	if err != nil {
		t.Fatalf("创建 docker client 失败: %v", err)
	}
	return &svc.ServiceContext{
		DockerClient:  cli,
		ProgressStore: svc.ProgressStoreType{},
		AutoUpdate:    module.NewAutoUpdateStore(),
		TaskHistory:   module.NewTaskHistoryStore(),
		RegistryAuth:  module.NewRegistryAuthStore(),
		Accelerator:   &module.AcceleratorStore{},
	}
}

// setupComposeFixture 布置一个 compose 托管的容器与新旧镜像：
//
//	旧容器 oldID（镜像 oldImage，带 compose labels）；新容器 newID（镜像 newImage）
//	oldImage 无 tag（悬空），newImage 带 demo/web:latest
func setupComposeFixture(f *fakeDaemon, oldID, newID, oldImage, newImage string) {
	labels := map[string]string{
		labelComposeProject:     "proj",
		labelComposeService:     "web",
		labelComposeWorkDir:     "/data/compose/proj",
		labelComposeConfigFiles: "/data/compose/proj/docker-compose.yml",
	}
	f.containers[oldID] = types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{
			ID:    oldID,
			Name:  "/proj-web-1",
			Image: oldImage,
			State: &types.ContainerState{Running: true, Status: "running"},
		},
		Config: &container.Config{Image: "demo/web:latest", Labels: labels},
	}
	f.containers[newID] = types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{
			ID:    newID,
			Name:  "/proj-web-1",
			Image: newImage,
			State: &types.ContainerState{Running: true, Status: "running"},
		},
		Config: &container.Config{Image: "demo/web:latest", Labels: labels},
	}
	// 重建前列表里是旧容器；composeUpExec 钩子会把它换成新容器
	f.list = []types.Container{
		{ID: oldID, Names: []string{"/proj-web-1"}, Image: "demo/web:latest", ImageID: oldImage, Labels: labels},
	}
	f.images[oldImage] = types.ImageInspect{ID: oldImage}
	f.images[newImage] = types.ImageInspect{ID: newImage, RepoTags: []string{"demo/web:latest"}}
	f.imageList = []image.Summary{
		{ID: oldImage, RepoTags: nil, Size: 100},
		{ID: newImage, RepoTags: []string{"demo/web:latest"}, Size: 100},
	}
}

// stubComposeRecreate 把 compose 重建钩子替换为：把列表从旧容器换成新容器
func stubComposeRecreate(t *testing.T, f *fakeDaemon, oldID, newID, oldImage, newImage string) {
	t.Helper()
	origExec := composeUpExec
	origPoll := healthCheckPollInterval
	healthCheckPollInterval = 0
	t.Cleanup(func() { composeUpExec = origExec; healthCheckPollInterval = origPoll })
	composeUpExec = func(sc *svc.ServiceContext, meta ComposeMeta, force bool) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		// 旧容器已被 compose 重建替换：列表里只剩新容器
		f.list = []types.Container{
			{ID: newID, Names: []string{"/proj-web-1"}, Image: "demo/web:latest", ImageID: newImage,
				Labels: map[string]string{labelComposeProject: "proj", labelComposeService: "web"}},
		}
		delete(f.containers, oldID)
		return nil
	}
}

func composeMetaForTest() ComposeMeta {
	return ComposeMeta{
		IsManaged:   true,
		Project:     "proj",
		Service:     "web",
		ConfigFiles: []string{"/tmp/docker-compose.yml"},
		WorkingDir:  "/tmp",
	}
}

// TestComposeUpdateExecutesCleanPolicy 复现 Issue #12：
// compose 通道更新成功后，必须按策略清理旧镜像并返回 Outcome（Cleaned=true）。
func TestComposeUpdateExecutesCleanPolicy(t *testing.T) {
	oldImage := "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	newImage := "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	oldID, newID := "cold1111111111111111111111111111111111111111111111111111111111111", "cnew2222222222222222222222222222222222222222222222222222222222222"

	f := newFakeDaemon()
	setupComposeFixture(f, oldID, newID, oldImage, newImage)
	stubComposeRecreate(t, f, oldID, newID, oldImage, newImage)

	sc := newFakeServiceContext(t, f)
	opts := UpdateOptions{SkipPull: true, OldImagePolicy: "clean"}
	outcome, err := UpdateContainerViaCompose(sc, composeMetaForTest(), "", true, opts, "t-clean")
	if err != nil {
		t.Fatalf("compose 更新意外失败: %v", err)
	}
	if !outcome.Cleaned {
		t.Fatalf("旧镜像未被清理（Issue #12 回归）：outcome=%+v", outcome)
	}
	if got := f.removed; len(got) != 1 || got[0] != oldImage {
		t.Fatalf("ImageRemove 调用 = %v, 期望 [%s]", got, oldImage)
	}
}

// TestComposeUpdateExecutesSnapshotPolicy 快照策略：打 tag 保留旧镜像，不删除
func TestComposeUpdateExecutesSnapshotPolicy(t *testing.T) {
	oldImage := "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	newImage := "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	oldID, newID := "cold3333333333333333333333333333333333333333333333333333333333333", "cnew4444444444444444444444444444444444444444444444444444444444444"

	f := newFakeDaemon()
	setupComposeFixture(f, oldID, newID, oldImage, newImage)
	stubComposeRecreate(t, f, oldID, newID, oldImage, newImage)

	sc := newFakeServiceContext(t, f)
	opts := UpdateOptions{
		SkipPull:       true,
		OldImagePolicy: "snapshot",
		SnapshotOptions: SnapshotOptions{
			Prefix:   "dh-snap",
			Template: "{name}:{date}-{time}",
			Keep:     3,
		},
	}
	outcome, err := UpdateContainerViaCompose(sc, composeMetaForTest(), "", true, opts, "t-snap")
	if err != nil {
		t.Fatalf("compose 更新意外失败: %v", err)
	}
	if outcome.SnapshotRef == "" {
		t.Fatalf("旧镜像未打快照（Issue #12 回归）：outcome=%+v", outcome)
	}
	if !strings.HasPrefix(outcome.SnapshotRef, "dh-snap/") {
		t.Fatalf("快照引用命名异常: %s", outcome.SnapshotRef)
	}
	if len(f.tagged) == 0 {
		t.Fatal("未调用 ImageTag 打快照")
	}
	for _, id := range f.removed {
		if id == oldImage {
			t.Fatalf("snapshot 策略不应删除旧镜像: %v", f.removed)
		}
	}
}

// TestComposeUpdateKeepPolicySkipsOldImageHandling keep 不做任何旧镜像处置
func TestComposeUpdateKeepPolicySkipsOldImageHandling(t *testing.T) {
	oldImage := "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	newImage := "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	oldID, newID := "cold5555555555555555555555555555555555555555555555555555555555555", "cnew6666666666666666666666666666666666666666666666666666666666666"

	f := newFakeDaemon()
	setupComposeFixture(f, oldID, newID, oldImage, newImage)
	stubComposeRecreate(t, f, oldID, newID, oldImage, newImage)

	sc := newFakeServiceContext(t, f)
	opts := UpdateOptions{SkipPull: true, OldImagePolicy: "keep"}
	outcome, err := UpdateContainerViaCompose(sc, composeMetaForTest(), "", true, opts, "t-keep")
	if err != nil {
		t.Fatalf("compose 更新意外失败: %v", err)
	}
	if outcome.Cleaned || outcome.SnapshotRef != "" {
		t.Fatalf("keep 策略不应处置旧镜像: %+v", outcome)
	}
	if len(f.removed) != 0 {
		t.Fatalf("keep 策略不应调用 ImageRemove: %v", f.removed)
	}
}

// TestComposeUpdateLegacyDeleteOldImageBool 兼容旧调用：DeleteOldImage=true（无 OldImagePolicy）等价 clean
func TestComposeUpdateLegacyDeleteOldImageBool(t *testing.T) {
	oldImage := "sha256:1212121212121212121212121212121212121212121212121212121212121212"
	newImage := "sha256:3434343434343434343434343434343434343434343434343434343434343434"
	oldID, newID := "cold7777777777777777777777777777777777777777777777777777777777777", "cnew8888888888888888888888888888888888888888888888888888888888888"

	f := newFakeDaemon()
	setupComposeFixture(f, oldID, newID, oldImage, newImage)
	stubComposeRecreate(t, f, oldID, newID, oldImage, newImage)

	sc := newFakeServiceContext(t, f)
	opts := UpdateOptions{SkipPull: true, DeleteOldImage: true}
	outcome, err := UpdateContainerViaCompose(sc, composeMetaForTest(), "", true, opts, "t-legacy")
	if err != nil {
		t.Fatalf("compose 更新意外失败: %v", err)
	}
	if !outcome.Cleaned {
		t.Fatalf("DeleteOldImage=true 应回退为 clean 并清理旧镜像: %+v", outcome)
	}
}
