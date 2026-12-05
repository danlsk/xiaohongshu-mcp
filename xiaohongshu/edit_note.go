package xiaohongshu

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
	"github.com/go-rod/rod/lib/proto"
	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

// EditNoteContent 编辑已发布/定时笔记。空字段表示不改。
type EditNoteContent struct {
	NoteTitle string   // 笔记管理里的标题，需完全一致，用于定位
	NewTitle  string   // 新标题
	Content   string   // 新正文（整段替换）
	Tags      []string // 新话题，随正文一起重写；只改话题时 Content 也要给
	VideoPath string   // 替换视频
	CoverPath string   // 替换封面（仅视频笔记）
	Extras    PostExtras
}

func noteManagerURL(host string) string {
	return "https://" + host + "/new/note-manager"
}

// EditNote 在笔记管理找到笔记 → 进入编辑页 → 按需修改 → 发布保存。
// 原地更新，点赞评论保留。
func EditNote(ctx context.Context, page *rod.Page, c EditNoteContent) error {
	if strings.TrimSpace(c.NoteTitle) == "" {
		return errors.New("缺少要编辑的笔记标题")
	}
	if c.NewTitle == "" && c.Content == "" && len(c.Tags) == 0 && c.VideoPath == "" && c.CoverPath == "" && !c.Extras.AIGenerated && c.Extras.Location == "" {
		return errors.New("没有要修改的内容")
	}
	if len(c.Tags) > 0 && c.Content == "" {
		return errors.New("修改话题需同时提供完整正文（content）")
	}

	pp := page.Context(ctx).Timeout(15 * time.Minute)
	acceptDialogs(pp)

	host, err := ensureCreatorSession(pp)
	if err != nil {
		return err
	}
	if err := pp.Navigate(noteManagerURL(host)); err != nil {
		return errors.Wrap(err, "打开笔记管理失败")
	}
	if err := pp.WaitLoad(); err != nil {
		logrus.Warnf("等待笔记管理加载出现问题: %v，继续尝试", err)
	}

	if err := openNoteEditor(pp, c.NoteTitle); err != nil {
		return err
	}

	if c.VideoPath != "" {
		if err := replaceVideo(pp, c.VideoPath); err != nil {
			return err
		}
	}
	if c.CoverPath != "" {
		if err := setVideoCover(pp, c.CoverPath); err != nil {
			return errors.Wrap(err, "替换封面失败")
		}
	}
	if c.NewTitle != "" {
		if err := replaceTitle(pp, c.NewTitle); err != nil {
			return err
		}
	}
	if c.Content != "" {
		if err := replaceContent(ctx, pp, c.Content, c.Tags); err != nil {
			return err
		}
	}

	if err := applyExtras(ctx, pp, c.Extras); err != nil {
		return err
	}

	if err := clickEditSave(pp); err != nil {
		return err
	}
	return waitEditSuccess(pp, 20*time.Second)
}

// openNoteEditor 按标题找到笔记卡片并点编辑（删除按钮右侧，编辑在它左边）
func openNoteEditor(page *rod.Page, title string) error {
	title = strings.TrimSpace(title)
	deadline := time.Now().Add(20 * time.Second)
	for {
		cards, err := page.Elements(".note-card")
		if err != nil {
			return errors.Wrap(err, "读取笔记列表失败")
		}
		for _, card := range cards {
			t, err := card.Element(".note-card__title")
			if err != nil {
				continue
			}
			text, err := t.Text()
			if err != nil || strings.TrimSpace(text) != title {
				continue
			}
			btn, err := editButton(card)
			if err != nil {
				return err
			}
			// 操作按钮平时 opacity:0，悬停卡片才显示
			if err := card.ScrollIntoView(); err != nil {
				return errors.Wrap(err, "滚动到笔记卡片失败")
			}
			if err := humanize.Hover(card); err != nil {
				return errors.Wrap(err, "悬停笔记卡片失败")
			}
			time.Sleep(300 * time.Millisecond)
			if err := humanize.Click(btn); err != nil {
				return errors.Wrap(err, "点击编辑按钮失败")
			}
			return waitEditorReady(page)
		}
		if time.Now().After(deadline) {
			return errors.Errorf("笔记管理首页未找到标题为 %q 的笔记", title)
		}
		time.Sleep(time.Second)
	}
}

// editButton 取删除按钮前一个操作按钮，绝不返回删除按钮
func editButton(card *rod.Element) (*rod.Element, error) {
	btns, err := card.Elements("span.note-card__action-btn")
	if err != nil {
		return nil, errors.Wrap(err, "读取卡片操作按钮失败")
	}
	for i, b := range btns {
		cls, err := b.Attribute("class")
		if err != nil || cls == nil || !hasExactClass(*cls, "note-card__action-btn--del") {
			continue
		}
		if i == 0 {
			break
		}
		prev := btns[i-1]
		if pc, err := prev.Attribute("class"); err == nil && pc != nil && strings.Contains(*pc, "--del") {
			break
		}
		return prev, nil
	}
	return nil, errors.New("未找到编辑按钮（页面结构可能已变化）")
}

// waitEditorReady 等跳到 /publish/update 且标题框出现
func waitEditorReady(page *rod.Page) error {
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if info, err := page.Info(); err == nil && strings.Contains(info.URL, "/publish/update") {
			if _, err := page.Timeout(20 * time.Second).Element("div.d-input input"); err != nil {
				return errors.Wrap(err, "编辑页标题框未出现")
			}
			time.Sleep(2 * time.Second) // 等编辑器回填原内容
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return errors.New("未进入笔记编辑页")
}

func replaceTitle(page *rod.Page, title string) error {
	el, err := page.Element("div.d-input input")
	if err != nil {
		return errors.Wrap(err, "查找标题输入框失败")
	}
	if err := el.SelectAllText(); err != nil {
		return errors.Wrap(err, "选中原标题失败")
	}
	if err := el.Input(title); err != nil {
		return errors.Wrap(err, "输入新标题失败")
	}
	return nil
}

// replaceContent 清空正文后重新输入正文和话题
func replaceContent(ctx context.Context, page *rod.Page, content string, tags []string) error {
	el, err := getContentElement(page, contentElemTimeout)
	if err != nil {
		return err
	}
	if err := clearEditor(page, el); err != nil {
		return err
	}
	if err := humanize.Type(ctx, el, content); err != nil {
		return errors.Wrap(err, "输入正文失败")
	}
	if len(tags) > 0 {
		if err := startEditorTail(el); err != nil {
			return err
		}
	}
	return inputTags(ctx, el, tags)
}

// clearEditor 选中编辑器全部内容后按退格。
// contenteditable 不支持 SelectAllText，这里用最小 JS 设置选区，删除走真实按键。
func clearEditor(page *rod.Page, el *rod.Element) error {
	if err := el.Focus(); err != nil {
		return errors.Wrap(err, "聚焦正文失败")
	}
	if _, err := el.Eval(`() => {
		const r = document.createRange();
		r.selectNodeContents(this);
		const s = window.getSelection();
		s.removeAllRanges();
		s.addRange(r);
	}`); err != nil {
		return errors.Wrap(err, "选中正文失败")
	}
	time.Sleep(200 * time.Millisecond)
	if err := page.Keyboard.Type(input.Backspace); err != nil {
		return errors.Wrap(err, "删除原正文失败")
	}
	time.Sleep(500 * time.Millisecond)

	text, err := el.Text()
	if err == nil && strings.TrimSpace(text) != "" {
		return errors.New("原正文未清空，中止以免内容重复")
	}
	return nil
}

// replaceVideo 编辑页直接往视频上传框塞新文件，等处理完
func replaceVideo(page *rod.Page, videoPath string) error {
	inputs, err := page.Elements(`input[type="file"]`)
	if err != nil {
		return errors.Wrap(err, "查找视频上传框失败")
	}
	for _, in := range inputs {
		accept, err := in.Attribute("accept")
		if err != nil || accept == nil || !isVideoAccept(*accept) {
			continue
		}
		if err := in.SetFiles([]string{videoPath}); err != nil {
			return errors.Wrap(err, "上传新视频失败")
		}
		time.Sleep(3 * time.Second) // 等按钮先进入处理中状态
		if _, err := waitForPublishButtonClickable(page, 10*time.Minute); err != nil {
			return errors.Wrap(err, "新视频处理超时")
		}
		slog.Info("视频已替换", "video", videoPath)
		return nil
	}
	return errors.New("编辑页未找到视频上传框（可能是图文笔记）")
}

// acceptDialogs 自动确认原生弹窗（如未保存离开的 beforeunload），避免关页时卡住
func acceptDialogs(page *rod.Page) {
	go page.EachEvent(func(e *proto.PageJavascriptDialogOpening) {
		_ = proto.PageHandleJavaScriptDialog{Accept: true}.Call(page)
	})()
}

// clickEditSave 编辑页只有一个居中的「发布」按钮（发布页是 暂存离开+发布 两个），点控件中心
func clickEditSave(page *rod.Page) error {
	btn, err := waitForPublishButtonClickable(page, 15*time.Second)
	if err != nil {
		return err
	}
	if err := btn.elem.ScrollIntoView(); err != nil {
		return errors.Wrap(err, "滚动到发布按钮失败")
	}
	time.Sleep(200 * time.Millisecond)
	shape, err := btn.elem.Shape()
	if err != nil || len(shape.Quads) == 0 {
		return errors.New("获取发布按钮位置失败")
	}
	r := shape.Quads[0]
	center := proto.Point{X: (r[0] + r[4]) / 2, Y: (r[1] + r[5]) / 2}
	if err := humanize.ClickAt(page, center); err != nil {
		return errors.Wrap(err, "点击发布按钮失败")
	}
	return nil
}

// waitEditSuccess 编辑保存成功会跳到 /publish/editSuccess 或 /publish/success
func waitEditSuccess(page *rod.Page, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if info, err := page.Info(); err == nil && strings.Contains(strings.ToLower(info.URL), "success") {
			slog.Info("笔记编辑已保存", "url", info.URL)
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return errors.New("编辑未确认保存：点击发布后未跳转到成功页")
}
