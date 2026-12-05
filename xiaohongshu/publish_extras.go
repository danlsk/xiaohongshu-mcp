package xiaohongshu

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/pkg/errors"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

const aiDeclarationOption = "笔记含AI合成内容"

// PostExtras 发布/编辑共用的附加设置
type PostExtras struct {
	AIGenerated bool   // 内容类型声明：笔记含AI合成内容
	Location    string // 地点名称，需与搜索结果名称完全一致
}

// applyExtras 按需设置 AI 声明与地点
func applyExtras(ctx context.Context, page *rod.Page, ex PostExtras) error {
	if ex.AIGenerated {
		if err := setAIDeclaration(page); err != nil {
			return errors.Wrap(err, "设置AI合成声明失败")
		}
	}
	if ex.Location != "" {
		if err := setLocation(ctx, page, ex.Location); err != nil {
			return errors.Wrap(err, "设置地点失败")
		}
	}
	return nil
}

// findSelect 找显示文字包含任一关键词的下拉框
func findSelect(page *rod.Page, keywords ...string) (*rod.Element, string, error) {
	sels, err := page.Elements(".d-select")
	if err != nil {
		return nil, "", err
	}
	for _, s := range sels {
		c, err := s.Element(".d-select-content")
		if err != nil {
			continue
		}
		text, _ := c.Text()
		text = strings.TrimSpace(text)
		for _, k := range keywords {
			if strings.Contains(text, k) {
				return s, text, nil
			}
		}
	}
	return nil, "", errors.Errorf("未找到下拉框: %v", keywords)
}

// clickOrDOM 真实点击，命中失败时退回 DOM 点击
func clickOrDOM(el *rod.Element) error {
	if err := humanize.Click(el); err != nil {
		if _, jsErr := el.Eval(`() => this.click()`); jsErr != nil {
			return errors.Wrapf(err, "点击失败（DOM 点击也失败: %v）", jsErr)
		}
	}
	return nil
}

// setAIDeclaration 内容类型声明下拉选「笔记含AI合成内容」
func setAIDeclaration(page *rod.Page) error {
	sel, text, err := findSelect(page, "内容类型声明", aiDeclarationOption)
	if err != nil {
		return err
	}
	if text == aiDeclarationOption {
		return nil // 已选
	}
	if err := sel.ScrollIntoView(); err != nil {
		return errors.Wrap(err, "滚动到内容类型声明失败")
	}
	if err := humanize.Click(sel); err != nil {
		return errors.Wrap(err, "打开内容类型声明失败")
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		opts, err := page.Elements(".d-option")
		if err == nil {
			for _, o := range opts {
				name, err := o.Element(".d-option-name")
				if err != nil {
					continue
				}
				if t, _ := name.Text(); strings.TrimSpace(t) == aiDeclarationOption {
					if err := clickOrDOM(o); err != nil {
						return err
					}
					slog.Info("已声明笔记含AI合成内容")
					return nil
				}
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("未找到「笔记含AI合成内容」选项")
}

// setLocation 添加地点：输入名称，只选名称完全一致的结果，避免挂错地点
func setLocation(ctx context.Context, page *rod.Page, name string) error {
	name = strings.TrimSpace(name)
	sel, text, err := findSelect(page, "添加地点", name)
	if err != nil {
		return err
	}
	if text == name {
		return nil // 已是该地点
	}
	if err := sel.ScrollIntoView(); err != nil {
		return errors.Wrap(err, "滚动到地点失败")
	}
	if err := humanize.Click(sel); err != nil {
		return errors.Wrap(err, "打开地点选择失败")
	}
	input, err := sel.Element("input")
	if err != nil {
		return errors.Wrap(err, "未找到地点输入框")
	}
	if err := humanize.Type(ctx, input, name); err != nil {
		return errors.Wrap(err, "输入地点失败")
	}

	var seen []string
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		items, err := page.Elements(".option-item")
		if err == nil {
			seen = seen[:0]
			for _, it := range items {
				n, err := it.Element(".option-name")
				if err != nil {
					continue
				}
				t, _ := n.Text()
				t = strings.TrimSpace(t)
				seen = append(seen, t)
				if t == name {
					if err := clickOrDOM(it); err != nil {
						return err
					}
					slog.Info("已设置地点", "location", name)
					return nil
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return errors.Errorf("搜索结果中没有名称完全一致的地点 %q，看到: %v", name, seen)
}
