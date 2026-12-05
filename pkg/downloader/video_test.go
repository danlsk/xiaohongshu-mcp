package downloader

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 最小 mp4 文件头（ftyp box）
var mp4Head = []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0, 'm', 'p', '4', '2', 'i', 's', 'o', 'm'}

func TestDownloadVideo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v.mp4" {
			w.Write(append(mp4Head, make([]byte, 1024)...))
			return
		}
		w.Write([]byte("<html>not a video</html>"))
	}))
	defer srv.Close()
	dir := t.TempDir()

	path, err := DownloadVideo(srv.URL+"/v.mp4", dir)
	if err != nil {
		t.Fatalf("下载 mp4 失败: %v", err)
	}
	if !strings.HasSuffix(path, ".mp4") {
		t.Fatalf("扩展名不对: %s", path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("文件未保存: %v", err)
	}

	if _, err := DownloadVideo(srv.URL+"/page", dir); err == nil {
		t.Fatal("非视频内容应报错")
	}
	parts, _ := filepath.Glob(filepath.Join(dir, "*.part"))
	if len(parts) != 0 {
		t.Fatalf("临时文件未清理: %v", parts)
	}
}
