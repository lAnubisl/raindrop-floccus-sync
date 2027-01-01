package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"raindrop-floccus-sync/internal/helpers"
	"raindrop-floccus-sync/internal/models"
)

type RaindropApiClient struct {
	client      *http.Client
	root, token string
	gate        chan struct{}
	nextRequest time.Time
}

func NewRaindropApiClient(token string, timeout time.Duration, transport http.RoundTripper, root string) *RaindropApiClient {
	if root == "" {
		root = "https://api.raindrop.io/rest/v1/"
	}
	return &RaindropApiClient{token: token, root: root, gate: make(chan struct{}, 1), client: &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *RaindropApiClient) send(ctx context.Context, method, path string, body any, allowEmpty bool) (map[string]json.RawMessage, error) {
	select {
	case c.gate <- struct{}{}:
		defer func() { <-c.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	write := method != http.MethodGet
	payload, err := marshalRequestPayload(body)
	if err != nil {
		return nil, err
	}
	for {
		if err = waitUntil(ctx, c.nextRequest); err != nil {
			return nil, err
		}
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		result, retry, err := c.sendOnce(ctx, method, path, payload, body != nil, write, allowEmpty)
		if err != nil {
			return nil, err
		}
		if retry {
			continue
		}
		return result, nil
	}
}
func marshalRequestPayload(body any) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("invalid API request")
	}
	return payload, nil
}
func (c *RaindropApiClient) sendOnce(ctx context.Context, method, path string, payload []byte, hasBody, write, allowEmpty bool) (map[string]json.RawMessage, bool, error) {
	requestCtx := ctx
	if write {
		requestCtx = context.WithoutCancel(ctx)
	}
	request, err := http.NewRequestWithContext(requestCtx, method, c.root+path, bytes.NewReader(payload))
	if err != nil {
		return nil, false, fmt.Errorf("invalid API endpoint")
	}
	setRequestHeaders(request, c.token, hasBody)
	response, err := c.client.Do(request)
	if err != nil {
		return nil, false, requestFailure(ctx, write)
	}
	retry := retryAfter(response.Header)
	c.updateRequestDelay(response, retry)
	if response.StatusCode == 429 && write {
		_ = response.Body.Close()
		return nil, true, nil
	}
	result, err := readAPIResponse(response, retry, allowEmpty, write)
	return result, false, err
}
func setRequestHeaders(request *http.Request, token string, hasBody bool) {
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")
	if hasBody {
		request.Header.Set("Content-Type", "application/json")
	}
}
func requestFailure(ctx context.Context, write bool) error {
	if !write && ctx.Err() != nil {
		return ctx.Err()
	}
	return &models.Failure{Message: "Raindrop request failed or timed out.", Transient: true, OutcomeUnknown: write}
}
func (c *RaindropApiClient) updateRequestDelay(response *http.Response, retry time.Duration) {
	if response.StatusCode != 429 && response.Header.Get("X-RateLimit-Remaining") != "0" {
		return
	}
	delay := retry
	if delay < 0 {
		delay = time.Minute
	}
	next := time.Now().Add(delay)
	if next.After(c.nextRequest) {
		c.nextRequest = next
	}
}
func readAPIResponse(response *http.Response, retry time.Duration, allowEmpty, write bool) (map[string]json.RawMessage, error) {
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_ = response.Body.Close()
		transient := response.StatusCode == 408 || response.StatusCode == 429 || response.StatusCode >= 500
		return nil, &models.Failure{Message: fmt.Sprintf("Raindrop returned HTTP %d.", response.StatusCode), Status: response.StatusCode, Transient: transient, Fatal: response.StatusCode == 401 || response.StatusCode == 403, OutcomeUnknown: write && transient, RetryAfter: max(0, retry)}
	}
	if response.StatusCode == 204 {
		_ = response.Body.Close()
		if allowEmpty {
			return nil, nil
		}
		return nil, invalidResponse(write)
	}
	data, readErr := io.ReadAll(io.LimitReader(response.Body, 16*1024*1024+1))
	_ = response.Body.Close()
	if readErr != nil || len(data) > 16*1024*1024 {
		return nil, invalidResponse(write)
	}
	var result map[string]json.RawMessage
	if json.Unmarshal(data, &result) != nil || !bytes.Equal(bytes.TrimSpace(result["result"]), []byte("true")) {
		return nil, invalidResponse(write)
	}
	return result, nil
}
func invalidResponse(write bool) error {
	return &models.Failure{Message: "The Raindrop response is incomplete, inconsistent or malformed.", Transient: true, OutcomeUnknown: write}
}
func waitUntil(ctx context.Context, t time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	delay := time.Until(t)
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func retryAfter(h http.Header) time.Duration {
	if value := h.Get("Retry-After"); value != "" {
		if seconds, err := strconv.ParseInt(value, 10, 32); err == nil {
			return max(0, time.Duration(seconds)*time.Second)
		}
		if date, err := http.ParseTime(value); err == nil {
			return max(0, time.Until(date))
		}
	}
	if seconds, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && seconds >= -62135596800 && seconds <= 253402300799 {
		delay := time.Unix(seconds, 0).Sub(time.Now())
		return max(0, delay)
	}
	return -1
}
func readItems(root map[string]json.RawMessage) ([]json.RawMessage, error) {
	var items []json.RawMessage
	if json.Unmarshal(root["items"], &items) != nil || items == nil {
		return nil, invalidResponse(false)
	}
	return items, nil
}
func readID(raw json.RawMessage) (int64, error) {
	var id int64
	if len(raw) == 0 || string(raw) == "null" || json.Unmarshal(raw, &id) != nil {
		return 0, invalidResponse(false)
	}
	return id, nil
}
func readText(raw json.RawMessage) (string, error) {
	var text string
	if len(raw) == 0 || string(raw) == "null" || json.Unmarshal(raw, &text) != nil {
		return "", invalidResponse(false)
	}
	return text, nil
}
func readCollection(raw json.RawMessage) (models.Collection, error) {
	var m map[string]json.RawMessage
	var c models.Collection
	if json.Unmarshal(raw, &m) != nil {
		return c, invalidResponse(false)
	}
	id, err := readID(m["_id"])
	if err != nil || id <= 0 {
		return c, invalidResponse(false)
	}
	c.ID = id
	c.Title, err = readText(m["title"])
	if err != nil {
		return c, err
	}
	if parent, ok := m["parent"]; ok && string(parent) != "null" {
		var ref map[string]json.RawMessage
		if json.Unmarshal(parent, &ref) != nil {
			return c, invalidResponse(false)
		}
		id, err := readID(ref["$id"])
		if err != nil || id <= 0 || id == c.ID {
			return c, invalidResponse(false)
		}
		c.ParentID = &id
	}
	return c, nil
}
func readBookmark(raw json.RawMessage) (models.RaindropBookmark, error) {
	var m, ref map[string]json.RawMessage
	var b models.RaindropBookmark
	if json.Unmarshal(raw, &m) != nil || json.Unmarshal(m["collection"], &ref) != nil {
		return b, invalidResponse(false)
	}
	var err error
	b.ID, err = readID(m["_id"])
	if err != nil || b.ID <= 0 {
		return b, invalidResponse(false)
	}
	b.CollectionID, err = readID(ref["$id"])
	if err != nil || (b.CollectionID <= 0 && b.CollectionID != -1 && b.CollectionID != -99) {
		return b, invalidResponse(false)
	}
	b.Title, err = readText(m["title"])
	if err != nil {
		return b, err
	}
	b.Link, err = readText(m["link"])
	if err != nil || strings.TrimSpace(b.Link) == "" {
		return b, invalidResponse(false)
	}
	return b, nil
}
func (c *RaindropApiClient) Collections(ctx context.Context) ([]models.Collection, error) {
	out := []models.Collection{}
	seen := map[int64]models.Collection{}
	for _, path := range []string{"collections", "collections/childrens"} {
		response, err := c.send(ctx, "GET", path, nil, false)
		if err != nil {
			return nil, err
		}
		items, err := readItems(response)
		if err != nil {
			return nil, err
		}
		for _, raw := range items {
			v, err := readCollection(raw)
			if err != nil {
				return nil, err
			}
			if previous, ok := seen[v.ID]; ok {
				if previous.Title != v.Title || !helpers.EqualParent(previous.ParentID, v.ParentID) {
					return nil, invalidResponse(false)
				}
				continue
			}
			seen[v.ID] = v
			out = append(out, v)
		}
	}
	return out, nil
}
func (c *RaindropApiClient) Bookmarks(ctx context.Context) ([]models.RaindropBookmark, error) {
	out := []models.RaindropBookmark{}
	seen := map[int64]bool{}
	for page := 0; ; page++ {
		response, err := c.send(ctx, "GET", fmt.Sprintf("raindrops/0?perpage=50&page=%d&sort=created", page), nil, false)
		if err != nil {
			return nil, err
		}
		items, err := readItems(response)
		if err != nil || len(items) > 50 {
			return nil, invalidResponse(false)
		}
		for _, raw := range items {
			v, err := readBookmark(raw)
			if err != nil || seen[v.ID] {
				return nil, invalidResponse(false)
			}
			seen[v.ID] = true
			if v.CollectionID != -99 {
				out = append(out, v)
			}
		}
		if len(items) < 50 {
			return out, nil
		}
	}
}
func (c *RaindropApiClient) SaveCollection(ctx context.Context, id int64, title string, parent *int64) (models.Collection, error) {
	if id < 0 || parent != nil && (*parent <= 0 || *parent == id) {
		return models.Collection{}, fmt.Errorf("invalid collection input")
	}
	var reference any
	if parent != nil {
		reference = map[string]int64{"$id": *parent}
	}
	path, method := "collection", "POST"
	if id > 0 {
		path = fmt.Sprintf("collection/%d", id)
		method = "PUT"
	}
	root, err := c.send(ctx, method, path, map[string]any{"title": title, "parent": reference}, false)
	if err != nil {
		return models.Collection{}, err
	}
	result, err := readCollection(root["item"])
	if err != nil || id > 0 && result.ID != id || !helpers.EqualParent(result.ParentID, parent) {
		return result, invalidResponse(true)
	}
	return result, nil
}
func (c *RaindropApiClient) SaveBookmark(ctx context.Context, id int64, title, link string, collection int64) (models.RaindropBookmark, error) {
	if id < 0 || strings.TrimSpace(link) == "" || len(utf16.Encode([]rune(title))) > 1000 || (collection <= 0 && collection != -1) {
		return models.RaindropBookmark{}, fmt.Errorf("invalid bookmark input")
	}
	body := map[string]any{"title": title, "link": link, "collection": map[string]int64{"$id": collection}}
	if id == 0 {
		root, err := c.send(ctx, "POST", "raindrops", map[string]any{"items": []any{body}}, false)
		if err != nil {
			return models.RaindropBookmark{}, err
		}
		items, err := readItems(root)
		if err != nil || len(items) != 1 {
			return models.RaindropBookmark{}, invalidResponse(true)
		}
		result, err := readBookmark(items[0])
		if err != nil || result.CollectionID != collection {
			return result, invalidResponse(true)
		}
		return result, nil
	}
	root, err := c.send(ctx, "PUT", fmt.Sprintf("raindrop/%d", id), body, false)
	if err != nil {
		return models.RaindropBookmark{}, err
	}
	result, err := readBookmark(root["item"])
	if err != nil || result.ID != id || result.CollectionID != collection {
		return result, invalidResponse(true)
	}
	return result, nil
}
func validateIDs(ids []int64) error {
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return fmt.Errorf("IDs must be positive and unique")
		}
		seen[id] = true
	}
	return nil
}
func (c *RaindropApiClient) TrashBookmarks(ctx context.Context, collection int64, ids []int64) error {
	if collection <= 0 && collection != -1 {
		return fmt.Errorf("invalid active collection")
	}
	if err := validateIDs(ids); err != nil {
		return err
	}
	for offset := 0; offset < len(ids); offset += 100 {
		_, err := c.send(ctx, "DELETE", fmt.Sprintf("raindrops/%d", collection), map[string]any{"ids": ids[offset:min(offset+100, len(ids))]}, true)
		if err != nil {
			return err
		}
	}
	return nil
}
func (c *RaindropApiClient) DeleteCollections(ctx context.Context, ids []int64) error {
	if err := validateIDs(ids); err != nil {
		return err
	}
	for offset := 0; offset < len(ids); offset += 100 {
		_, err := c.send(ctx, "DELETE", "collections", map[string]any{"ids": ids[offset:min(offset+100, len(ids))]}, true)
		if err != nil {
			return err
		}
	}
	return nil
}
