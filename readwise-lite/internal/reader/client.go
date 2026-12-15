// Package reader implements the subset of the public Reader v3 API used by the app.
package reader

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Client struct {
	api   string
	token string
	http  *http.Client
}

func New(token string) *Client {
	return &Client{api: "https://readwise.io/api/v3/", token: token, http: &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// NewForTesting always uses a dummy token, even if READWISE_TOKEN is set.
func NewForTesting(origin string) *Client {
	c := New("demo")
	c.api = origin + "/api/v3/"
	return c
}

type Tag struct {
	Name string `json:"name"`
}

type Article struct {
	Location string         `json:"location"`
	Tags     map[string]Tag `json:"tags"`
	ID       string         `json:"id"`
	Title    string         `json:"title"`
	Author   string         `json:"author"`
	Words    int            `json:"word_count"`
	Progress float64        `json:"reading_progress"`
	HTML     string         `json:"html_content"`
}

type Page struct {
	Articles []Article `json:"results"`
	Next     string    `json:"nextPageCursor"`
}

var (
	ErrNotFound  = errors.New("article not found")
	ErrRateLimit = errors.New("Reader rate limit reached")
)

func (c *Client) List(ctx context.Context, location, cursor string) (Page, error) {
	q := url.Values{"category": {"article"}, "limit": {"12"}}
	if location != "" {
		q.Set("location", location)
	}
	if cursor != "" {
		q.Set("pageCursor", cursor)
	}
	return c.list(ctx, q)
}

func (c *Client) Article(ctx context.Context, id string) (Article, error) {
	return c.document(ctx, id, true)
}

func (c *Client) Metadata(ctx context.Context, id string) (Article, error) {
	return c.document(ctx, id, false)
}

func (c *Client) document(ctx context.Context, id string, content bool) (Article, error) {
	q := url.Values{"id": {id}, "category": {"article"}}
	if content {
		q.Set("withHtmlContent", "true")
	}
	page, err := c.list(ctx, q)
	if err != nil {
		return Article{}, err
	}
	if len(page.Articles) != 1 || page.Articles[0].ID != id {
		return Article{}, ErrNotFound
	}
	return page.Articles[0], nil
}

func (c *Client) list(ctx context.Context, q url.Values) (Page, error) {
	var page Page
	err := c.request(ctx, http.MethodGet, "list/?"+q.Encode(), nil, &page)
	return page, err
}

func (c *Client) Save(ctx context.Context, id string, progress float64) error {
	return c.patch(ctx, id, "reading_progress", progress)
}

func (c *Client) SetTags(ctx context.Context, id string, names []string) error {
	return c.patch(ctx, id, "tags", names)
}

func (c *Client) Archive(ctx context.Context, id string) error {
	return c.patch(ctx, id, "location", "archive")
}

func (c *Client) patch(ctx context.Context, id, field string, value any) error {
	body, err := json.Marshal(map[string]any{field: value})
	if err != nil {
		return err
	}
	return c.request(ctx, http.MethodPatch, "update/"+url.PathEscape(id)+"/", body, nil)
}

func (c *Client) request(ctx context.Context, method, path string, body []byte, page *Page) error {
	req, err := http.NewRequestWithContext(ctx, method, c.api+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Token "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusTooManyRequests:
		return ErrRateLimit
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("Reader %s returned HTTP %d", method, res.StatusCode)
	}
	if page == nil {
		_, _ = io.Copy(io.Discard, res.Body)
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(page)
}
