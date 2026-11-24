// Package ai wraps DeepSeek's OpenAI-compatible chat completions API.
// It is the only place that talks to the model; handlers pass plain data in
// and get validated, schema-shaped results back.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"starfolio/internal/config"
)

// maxReadmeChars caps how much README text is sent to the model. Long READMEs
// add cost and latency without improving a short summary much.
const maxReadmeChars = 12000

// Client is a thin DeepSeek chat client. A nil or keyless client is inert.
type Client struct {
	key   string
	base  string
	model string
	http  *http.Client
}

// New builds a client from configuration. Timeouts default to 60s.
func New(cfg config.AI) *Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &Client{
		key:   cfg.APIKey,
		base:  strings.TrimRight(cfg.BaseURL, "/"),
		model: cfg.Model,
		http:  &http.Client{Timeout: timeout},
	}
}

// Enabled reports whether the client has credentials.
func (c *Client) Enabled() bool { return c != nil && c.key != "" }

// --- chat plumbing ---------------------------------------------------------

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	Temperature    float64         `json:"temperature"`
	Stream         bool            `json:"stream"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

// chat sends one completion request and returns the assistant text.
func (c *Client) chat(ctx context.Context, system, user string, temperature float64, maxTokens int) (string, error) {
	if !c.Enabled() {
		return "", errors.New("AI 未配置")
	}
	body := chatRequest{
		Model:          c.model,
		Messages:       []chatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}},
		Temperature:    temperature,
		Stream:         false,
		ResponseFormat: &responseFormat{Type: "json_object"},
		MaxTokens:      maxTokens,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("调用 DeepSeek 失败：%w", err)
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		var out chatResponse
		_ = json.Unmarshal(payload, &out)
		if out.Error != nil && out.Error.Message != "" {
			return "", fmt.Errorf("DeepSeek 返回 %d：%s", resp.StatusCode, out.Error.Message)
		}
		return "", fmt.Errorf("DeepSeek 返回 %d：%s", resp.StatusCode, snippet(payload))
	}
	var out chatResponse
	if err := json.Unmarshal(payload, &out); err != nil {
		return "", fmt.Errorf("解析 DeepSeek 响应失败：%w", err)
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", errors.New("DeepSeek 返回了空结果")
	}
	return out.Choices[0].Message.Content, nil
}

// --- README summary --------------------------------------------------------

// RepoInfo is the metadata shown alongside the README excerpt.
type RepoInfo struct {
	FullName    string
	Description string
	Language    string
	Topics      string
	Stars       int
}

// Summary is the hover-card payload. Every field is short by design.
type Summary struct {
	Tagline    string   `json:"tagline"`
	Summary    string   `json:"summary"`
	Highlights []string `json:"highlights"`
	Audience   string   `json:"audience"`
}

// Summarize turns a README into a compact, structured repository intro.
func (c *Client) Summarize(ctx context.Context, repo RepoInfo, readme string) (*Summary, error) {
	const system = `你是资深开源项目分析助手。你要根据 README 和仓库元数据，写一段简洁、准确的中文项目简介。
要求：
1. 只使用给定材料中的事实，不要编造功能、公司或数据。
2. 输出一个 JSON 对象，字段固定为 tagline、summary、highlights、audience。
3. tagline：一句话定位，最多 24 个汉字，不要句号。
4. summary：60-120 个汉字，说明它是什么、解决什么问题、最突出的特点。
5. highlights：恰好 3 条要点，每条最多 18 个汉字，以动词或名词短语开头，不要标点结尾。
6. audience：最多 16 个汉字，说明适合谁使用。
7. 全部使用简体中文；专有名词（如 React、Kubernetes）保留英文。
8. 不要输出 Markdown，不要输出 JSON 以外的任何文字。`

	var b strings.Builder
	b.WriteString("仓库元数据：\n")
	fmt.Fprintf(&b, "- 全名：%s\n", repo.FullName)
	if repo.Description != "" {
		fmt.Fprintf(&b, "- 官方描述：%s\n", repo.Description)
	}
	if repo.Language != "" {
		fmt.Fprintf(&b, "- 主要语言：%s\n", repo.Language)
	}
	if repo.Topics != "" {
		fmt.Fprintf(&b, "- 话题：%s\n", repo.Topics)
	}
	if repo.Stars > 0 {
		fmt.Fprintf(&b, "- Stars：%d\n", repo.Stars)
	}
	b.WriteString("\nREADME 内容（可能被截断）：\n")
	if strings.TrimSpace(readme) == "" {
		b.WriteString("（没有可用的 README，请仅根据元数据谨慎总结）\n")
	} else {
		b.WriteString(truncate(readme, maxReadmeChars))
	}

	raw, err := c.chat(ctx, system, b.String(), 0.3, 700)
	if err != nil {
		return nil, err
	}
	var s Summary
	if err := decodeJSONObject(raw, &s); err != nil {
		return nil, fmt.Errorf("解析简介结果失败：%w", err)
	}
	s.Tagline = truncateRunes(strings.TrimSpace(s.Tagline), 40)
	s.Summary = truncateRunes(strings.TrimSpace(s.Summary), 300)
	s.Audience = truncateRunes(strings.TrimSpace(s.Audience), 40)
	highlights := make([]string, 0, 3)
	for _, h := range s.Highlights {
		h = truncateRunes(strings.TrimSpace(h), 40)
		if h != "" {
			highlights = append(highlights, h)
		}
		if len(highlights) == 3 {
			break
		}
	}
	s.Highlights = highlights
	if s.Tagline == "" && s.Summary == "" {
		return nil, errors.New("AI 没有给出有效内容")
	}
	return &s, nil
}

// --- repository classification --------------------------------------------

// Category is one of the fixed buckets a repository may be filed into.
type Category struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// Categories is deliberately a small, closed set: classification is stable,
// predictable and cheap, not an open-ended taxonomy.
var Categories = []Category{
	{Slug: "ai", Name: "AI / 机器学习"},
	{Slug: "frontend", Name: "前端 / 界面"},
	{Slug: "backend", Name: "后端 / 服务"},
	{Slug: "mobile", Name: "移动端"},
	{Slug: "data", Name: "数据 / 数据库"},
	{Slug: "devops", Name: "DevOps / 基础设施"},
	{Slug: "tools", Name: "开发工具 / 效率"},
	{Slug: "systems", Name: "系统 / 底层"},
	{Slug: "security", Name: "安全 / 隐私"},
	{Slug: "learning", Name: "学习 / 资源"},
	{Slug: "other", Name: "其他"},
}

// CategoryName maps a slug to its display name, falling back to "其他".
func CategoryName(slug string) string {
	for _, c := range Categories {
		if c.Slug == slug {
			return c.Name
		}
	}
	return "其他"
}

// ValidCategory reports whether a slug is part of the closed set.
func ValidCategory(slug string) bool {
	for _, c := range Categories {
		if c.Slug == slug {
			return true
		}
	}
	return false
}

// ClassifyItem is the minimal repository data needed for classification.
type ClassifyItem struct {
	ID          uint
	FullName    string
	Description string
	Language    string
	Topics      string
}

// Classify assigns each item exactly one category slug. Items the model fails
// to classify are safely filed under "other".
func (c *Client) Classify(ctx context.Context, items []ClassifyItem) (map[uint]string, error) {
	result := make(map[uint]string, len(items))
	if len(items) == 0 {
		return result, nil
	}

	var sb strings.Builder
	sb.WriteString("把下面的 GitHub 仓库分别归入给定的类别。类别是封闭集合，必须是下列 slug 之一：\n")
	for _, cat := range Categories {
		fmt.Fprintf(&sb, "- %s：%s\n", cat.Slug, cat.Name)
	}
	sb.WriteString("\n判断依据依次为：README/描述、项目名、主要语言、话题。\n")
	sb.WriteString("要求：\n")
	sb.WriteString("1. 每个仓库只选一个最贴切的类别；不确定时用 other。\n")
	sb.WriteString("2. 仅输出 JSON，格式为 {\"results\":[{\"id\":仓库id,\"category\":\"slug\"}]}，不要输出其他文字。\n")
	sb.WriteString("3. id 必须原样返回，不能新增或遗漏。\n\n仓库列表：\n")
	for _, it := range items {
		fmt.Fprintf(&sb, "- id=%d | %s | 描述:%s | 语言:%s | 话题:%s\n",
			it.ID, it.FullName, blank(it.Description), blank(it.Language), blank(it.Topics))
	}

	raw, err := c.chat(ctx, "你是严谨的开源项目分类助手。", sb.String(), 0.1, 1200)
	if err != nil {
		return nil, err
	}
	var out struct {
		Results []struct {
			ID       uint   `json:"id"`
			Category string `json:"category"`
		} `json:"results"`
	}
	if err := decodeJSONObject(raw, &out); err != nil {
		return nil, fmt.Errorf("解析分类结果失败：%w", err)
	}

	known := make(map[uint]bool, len(items))
	for _, it := range items {
		known[it.ID] = true
	}
	for _, r := range out.Results {
		if !known[r.ID] {
			continue
		}
		if ValidCategory(r.Category) && r.Category != "other" {
			result[r.ID] = r.Category
		} else {
			result[r.ID] = "other"
		}
	}
	// Anything the model skipped is filed under "other" rather than retried.
	for id := range known {
		if _, ok := result[id]; !ok {
			result[id] = "other"
		}
	}
	return result, nil
}

// --- helpers ---------------------------------------------------------------

// decodeJSONObject tolerates fenced code blocks and prose around the object.
func decodeJSONObject(raw string, dst any) error {
	raw = strings.TrimSpace(raw)
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start < 0 || end <= start {
		return errors.New("响应中没有 JSON 对象")
	}
	return json.Unmarshal([]byte(raw[start:end+1]), dst)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := s[:max]
	// Avoid splitting a multi-byte rune.
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut
}

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max])
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	return truncate(s, 300)
}

func blank(s string) string {
	if strings.TrimSpace(s) == "" {
		return "无"
	}
	return s
}
