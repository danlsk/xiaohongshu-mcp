package xiaohongshu

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/pkg/errors"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

// 笔记管理每页 10 条，最多点几次「加载更多」
const maxLoadMore = 10

// openNoteManager 打开笔记管理页
func openNoteManager(page *rod.Page) error {
	host, err := ensureCreatorSession(page)
	if err != nil {
		return err
	}
	if err := page.Navigate(noteManagerURL(host)); err != nil {
		return errors.Wrap(err, "打开笔记管理失败")
	}
	if err := page.WaitLoad(); err != nil {
		slog.Warn("等待笔记管理加载出现问题，继续尝试", "err", err)
	}
	return nil
}

// findNoteCard 按标题精确查找笔记卡片，找不到就点「加载更多」继续找
func findNoteCard(page *rod.Page, title string) (*rod.Element, error) {
	title = strings.TrimSpace(title)
	loads := 0
	deadline := time.Now().Add(20 * time.Second)
	for {
		if card := matchNoteCard(page, title); card != nil {
			return card, nil
		}
		if time.Now().After(deadline) {
			if loads >= maxLoadMore || !clickLoadMore(page) {
				return nil, errors.Errorf("笔记管理中未找到标题为 %q 的笔记", title)
			}
			loads++
			deadline = time.Now().Add(5 * time.Second)
		}
		time.Sleep(time.Second)
	}
}

func matchNoteCard(page *rod.Page, title string) *rod.Element {
	cards, err := page.Elements(".note-card")
	if err != nil {
		return nil
	}
	for _, card := range cards {
		t, err := card.Element(".note-card__title")
		if err != nil {
			continue
		}
		if text, err := t.Text(); err == nil && strings.TrimSpace(text) == title {
			return card
		}
	}
	return nil
}

// clickLoadMore 点击「加载更多」，没有该按钮返回 false
func clickLoadMore(page *rod.Page) bool {
	btn, err := page.Timeout(2*time.Second).ElementR("button", "^\\s*加载更多\\s*$")
	if err != nil {
		return false
	}
	if err := btn.ScrollIntoView(); err != nil {
		return false
	}
	return clickOrDOM(btn) == nil
}

// hoverCard 卡片操作按钮平时 opacity:0，悬停后才显示
func hoverCard(card *rod.Element) error {
	if err := card.ScrollIntoView(); err != nil {
		return errors.Wrap(err, "滚动到笔记卡片失败")
	}
	if err := humanize.Hover(card); err != nil {
		return errors.Wrap(err, "悬停笔记卡片失败")
	}
	time.Sleep(300 * time.Millisecond)
	return nil
}

// DeleteNote 删除笔记：确认弹窗里的标题与目标一致才点「确定」
func DeleteNote(ctx context.Context, page *rod.Page, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("缺少要删除的笔记标题")
	}
	pp := page.Context(ctx).Timeout(3 * time.Minute)
	if err := openNoteManager(pp); err != nil {
		return err
	}
	card, err := findNoteCard(pp, title)
	if err != nil {
		return err
	}
	if err := hoverCard(card); err != nil {
		return err
	}
	del, err := card.Element(".note-card__action-btn--del")
	if err != nil {
		return errors.Wrap(err, "未找到删除按钮")
	}
	if err := clickOrDOM(del); err != nil {
		return errors.Wrap(err, "点击删除按钮失败")
	}

	// 弹窗：删除后将无法恢复，确定要删除《标题(可能截断)》这篇笔记吗
	modal, err := pp.Timeout(5 * time.Second).Element(".d-modal-content")
	if err != nil {
		return errors.Wrap(err, "未出现删除确认弹窗")
	}
	text, _ := modal.Text()
	if !strings.Contains(text, titlePrefix(title, 6)) {
		cancelModal(pp)
		return errors.Errorf("确认弹窗的笔记与目标不符，已取消：%s", text)
	}
	ok, err := visibleButton(pp, "确定")
	if err != nil {
		cancelModal(pp)
		return err
	}
	if err := clickOrDOM(ok); err != nil {
		return errors.Wrap(err, "点击确定删除失败")
	}

	// 确认卡片消失
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(time.Second)
		if matchNoteCard(pp, title) == nil {
			slog.Info("笔记已删除", "title", title)
			return nil
		}
	}
	return errors.New("点击确定后笔记仍在列表中，删除可能未生效")
}

func titlePrefix(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// visibleButton 找文字完全一致且可见的按钮
func visibleButton(page *rod.Page, text string) (*rod.Element, error) {
	btns, err := page.Elements("button")
	if err != nil {
		return nil, err
	}
	for _, b := range btns {
		t, err := b.Text()
		if err != nil || strings.TrimSpace(t) != text {
			continue
		}
		if ok, _ := b.Visible(); ok {
			return b, nil
		}
	}
	return nil, errors.Errorf("未找到「%s」按钮", text)
}

func cancelModal(page *rod.Page) {
	if b, err := visibleButton(page, "取消"); err == nil {
		_ = clickOrDOM(b)
	}
}

// NotePreview 截取笔记管理里该笔记卡片（封面、标题、状态）的 PNG
func NotePreview(ctx context.Context, page *rod.Page, title string) ([]byte, error) {
	pp := page.Context(ctx).Timeout(2 * time.Minute)
	if err := openNoteManager(pp); err != nil {
		return nil, err
	}
	card, err := findNoteCard(pp, title)
	if err != nil {
		return nil, err
	}
	if err := card.ScrollIntoView(); err != nil {
		return nil, errors.Wrap(err, "滚动到笔记卡片失败")
	}
	time.Sleep(time.Second) // 等封面图加载
	img, err := card.Screenshot(proto.PageCaptureScreenshotFormatPng, 0)
	if err != nil {
		return nil, errors.Wrap(err, "截图失败")
	}
	return img, nil
}

// replaceImages 图文笔记换图：先按顺序追加新图，再删掉原有的图，
// 全程至少保留一张，最终顺序即传入顺序
func replaceImages(page *rod.Page, paths []string) error {
	old := countImages(page)
	if old == 0 {
		return errors.New("编辑页未找到图片（可能是视频笔记）")
	}
	for i, p := range paths {
		input, err := findImageUploadInput(page, false)
		if err != nil {
			return errors.Wrapf(err, "查找图片上传框失败(第%d张)", i+1)
		}
		if err := input.SetFiles([]string{p}); err != nil {
			return errors.Wrapf(err, "上传第%d张图片失败", i+1)
		}
		if err := waitImageCount(page, old+i+1, 60*time.Second); err != nil {
			return errors.Wrapf(err, "第%d张图片上传超时", i+1)
		}
		time.Sleep(time.Second)
	}

	for i := 0; i < old; i++ {
		cards, err := page.Elements(".img-container")
		if err != nil || len(cards) == 0 {
			return errors.New("读取图片列表失败")
		}
		first := cards[0]
		_ = humanize.Hover(first)
		btn, err := first.Element(".close-btn")
		if err != nil {
			return errors.Wrap(err, "未找到图片删除按钮")
		}
		if err := clickOrDOM(btn); err != nil {
			return errors.Wrap(err, "删除原图失败")
		}
		if err := waitImageCount(page, old+len(paths)-i-1, 10*time.Second); err != nil {
			return errors.Wrap(err, "删除原图后数量不对")
		}
	}
	slog.Info("图片已替换", "count", len(paths))
	return nil
}

func countImages(page *rod.Page) int {
	cards, err := page.Elements(".img-container")
	if err != nil {
		return 0
	}
	return len(cards)
}

func waitImageCount(page *rod.Page, want int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if countImages(page) == want {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return errors.Errorf("期望 %d 张图片，实际 %d 张", want, countImages(page))
}
