package xiaohongshu

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
	"github.com/pkg/errors"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

// TopicResult 单个话题的检查结果
type TopicResult struct {
	Tag         string   `json:"tag"`
	Exists      bool     `json:"exists"`                // 有同名已存在话题
	Views       string   `json:"views,omitempty"`       // 如 3.2亿浏览
	Suggestions []string `json:"suggestions,omitempty"` // 联想到的其它话题（含浏览量）
}

// CheckTopics 在发布页编辑器里逐个输入 #话题，读取联想结果。不会发布。
// 编辑器要先上传一张图才出现，这里用一张临时白图。
func CheckTopics(ctx context.Context, page *rod.Page, tags []string) ([]TopicResult, error) {
	if len(tags) == 0 {
		return nil, errors.New("没有要检查的话题")
	}
	action, err := NewPublishImageAction(page.Context(ctx))
	if err != nil {
		return nil, err
	}
	pp := action.page
	acceptDialogs(pp) // 离开未发布的页面时自动确认

	blank, err := writeBlankImage()
	if err != nil {
		return nil, err
	}
	defer os.Remove(blank)
	if err := uploadImages(pp, []string{blank}); err != nil {
		return nil, err
	}

	editor, err := getContentElement(pp, contentElemTimeout)
	if err != nil {
		return nil, err
	}

	results := make([]TopicResult, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(strings.TrimLeft(tag, "#"))
		if tag == "" {
			continue
		}
		r, err := checkOneTopic(ctx, pp, editor, tag)
		if err != nil {
			return results, errors.Wrapf(err, "检查话题[%s]失败", tag)
		}
		results = append(results, r)
	}
	return results, nil
}

func checkOneTopic(ctx context.Context, page *rod.Page, editor *rod.Element, tag string) (TopicResult, error) {
	r := TopicResult{Tag: tag}
	if err := clearEditor(page, editor); err != nil {
		return r, err
	}
	if err := humanize.Type(ctx, editor, "#"+tag); err != nil {
		return r, err
	}

	// 等联想列表出现并稳定
	var items []*rod.Element
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		items, _ = page.Elements("#creator-editor-topic-container .item")
		if len(items) > 0 {
			time.Sleep(800 * time.Millisecond)
			items, _ = page.Elements("#creator-editor-topic-container .item")
			break
		}
	}

	for _, it := range items {
		if ok, _ := it.Visible(); !ok {
			continue
		}
		name, num, isNew := readTopicItem(it)
		if name == "" || isNew {
			continue // 「新建话题」不算存在
		}
		if topicTextMatches(name, tag) {
			r.Exists = true
			r.Views = num
			continue
		}
		if len(r.Suggestions) < 5 {
			r.Suggestions = append(r.Suggestions, strings.TrimSpace(name+" "+num))
		}
	}
	_ = page.Keyboard.Type(input.Escape)
	return r, nil
}

// readTopicItem 读联想行：.name 话题名；.num 浏览量，新话题时带 newTopic 类
func readTopicItem(it *rod.Element) (name, num string, isNew bool) {
	if n, err := it.Element(".name"); err == nil {
		name, _ = n.Text()
		name = strings.TrimSpace(name)
	}
	if n, err := it.Element(".num"); err == nil {
		num, _ = n.Text()
		num = strings.TrimSpace(num)
		if cls, err := n.Attribute("class"); err == nil && cls != nil {
			isNew = hasExactClass(*cls, "newTopic")
		}
	}
	return name, num, isNew
}

// writeBlankImage 生成 3:4 白图临时文件
func writeBlankImage() (string, error) {
	img := image.NewRGBA(image.Rect(0, 0, 300, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 300; x++ {
			img.Set(x, y, color.White)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", errors.Wrap(err, "生成临时图片失败")
	}
	path := filepath.Join(os.TempDir(), "xhs_topic_check.png")
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		return "", errors.Wrap(err, "写入临时图片失败")
	}
	return path, nil
}
