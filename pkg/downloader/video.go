package downloader

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/h2non/filetype"
	"github.com/pkg/errors"
)

// DownloadVideo 下载视频 URL 到 saveDir，返回本地路径。
// 流式写盘，避免大文件占满内存；只接受视频文件。
func DownloadVideo(videoURL, saveDir string) (string, error) {
	if !IsImageURL(videoURL) {
		return "", errors.New("invalid video URL format")
	}
	if err := os.MkdirAll(saveDir, 0755); err != nil {
		return "", errors.Wrap(err, "failed to create save dir")
	}

	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(videoURL)
	if err != nil {
		return "", errors.Wrapf(err, "failed to download video from %s", videoURL)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download failed with status %d", resp.StatusCode)
	}

	sum := sha256.Sum256([]byte(videoURL))
	tmp, err := os.CreateTemp(saveDir, "video_*.part")
	if err != nil {
		return "", errors.Wrap(err, "failed to create temp file")
	}
	defer os.Remove(tmp.Name())

	if _, err := io.Copy(tmp, resp.Body); err != nil {
		tmp.Close()
		return "", errors.Wrap(err, "failed to save video")
	}
	if err := tmp.Close(); err != nil {
		return "", errors.Wrap(err, "failed to close temp file")
	}

	// 只读文件头判断类型
	head := make([]byte, 261)
	f, err := os.Open(tmp.Name())
	if err != nil {
		return "", errors.Wrap(err, "failed to open video")
	}
	n, _ := io.ReadFull(f, head)
	f.Close()

	kind, err := filetype.Match(head[:n])
	if err != nil || !filetype.IsVideo(head[:n]) {
		return "", errors.New("downloaded file is not a valid video")
	}

	path := filepath.Join(saveDir, fmt.Sprintf("video_%x_%d.%s", sum[:6], time.Now().Unix(), kind.Extension))
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", errors.Wrap(err, "failed to move video")
	}
	return path, nil
}
