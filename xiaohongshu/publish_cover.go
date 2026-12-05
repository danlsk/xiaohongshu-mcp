package xiaohongshu

import (
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/pkg/errors"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

// setVideoCover 上传自定义视频封面：编辑封面 → 上传封面 → 选图 → 确定。
// 发布页与编辑页共用同一套封面弹窗。
func setVideoCover(page *rod.Page, coverPath string) error {
	if _, err := os.Stat(coverPath); err != nil {
		return errors.Wrapf(err, "封面文件不存在: %s", coverPath)
	}

	pp := page.Timeout(60 * time.Second)
	defer pp.CancelTimeout()

	entry, err := pp.Element(".cover-edit-entry")
	if err != nil {
		return errors.Wrap(err, "未找到编辑封面入口")
	}
	if err := entry.ScrollIntoView(); err != nil {
		return errors.Wrap(err, "滚动到编辑封面入口失败")
	}
	if err := humanize.Click(entry); err != nil {
		return errors.Wrap(err, "点击编辑封面失败")
	}

	// 切到“上传封面”页签
	tab, err := pp.ElementR("h6.d-tabs-header-label", "^\\s*上传封面\\s*$")
	if err != nil {
		return errors.Wrap(err, "未找到上传封面页签")
	}
	if err := humanize.Click(tab); err != nil {
		return errors.Wrap(err, "切换上传封面页签失败")
	}

	input, err := waitCoverImageInput(pp)
	if err != nil {
		return err
	}
	if err := input.SetFiles([]string{coverPath}); err != nil {
		return errors.Wrap(err, "上传封面图片失败")
	}

	// 图片处理完后“确定”才可点
	confirm, err := waitCoverConfirmEnabled(pp)
	if err != nil {
		return err
	}
	if err := humanize.Click(confirm); err != nil {
		return errors.Wrap(err, "点击封面确定失败")
	}

	if err := waitCoverModalClosed(page, 15*time.Second); err != nil {
		return err
	}
	slog.Info("自定义封面已设置", "cover", coverPath)
	return nil
}

// waitCoverImageInput 等弹窗里的图片上传框出现（页面上另一个是视频上传框）
func waitCoverImageInput(page *rod.Page) (*rod.Element, error) {
	for page.GetContext().Err() == nil {
		inputs, err := page.Elements(`input[type="file"]`)
		if err != nil {
			return nil, errors.Wrap(err, "查找封面上传框失败")
		}
		for _, in := range inputs {
			accept, err := in.Attribute("accept")
			if err == nil && accept != nil && acceptsImage(*accept) {
				return in, nil
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return nil, errors.New("等待封面上传框超时")
}

// waitCoverConfirmEnabled 等“确定”按钮去掉 disabled
func waitCoverConfirmEnabled(page *rod.Page) (*rod.Element, error) {
	for page.GetContext().Err() == nil {
		btns, err := page.Elements("button.btn-confirm")
		if err != nil {
			return nil, errors.Wrap(err, "查找封面确定按钮失败")
		}
		for _, b := range btns {
			if !isElementVisible(b) {
				continue
			}
			cls, err := b.Attribute("class")
			if err == nil && cls != nil && !hasExactClass(*cls, "disabled") {
				return b, nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return nil, errors.New("等待封面确定按钮可点击超时（图片可能未处理完）")
}

// waitCoverModalClosed 确认封面弹窗已关闭
func waitCoverModalClosed(page *rod.Page, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		btns, err := page.Elements("button.btn-confirm")
		if err != nil {
			return errors.Wrap(err, "检查封面弹窗失败")
		}
		open := false
		for _, b := range btns {
			if isElementVisible(b) {
				open = true
				break
			}
		}
		if !open {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("封面弹窗未关闭，封面可能未保存")
}

// isVideoAccept 判断 accept 是否为视频上传框
func isVideoAccept(accept string) bool {
	accept = strings.ToLower(accept)
	return strings.Contains(accept, ".mp4") || strings.Contains(accept, "video/")
}
