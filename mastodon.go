package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// mastodon talks to the instance that hosts the official account: it posts a published
// round (with the account's token) and reads public timelines for the import (no token).
type mastodon struct {
	instance string // https://bolha.us
	token    string // the account's token; empty turns posting off
	client   *http.Client
}

// enabled: posting is on only with a token (phase 1 runs without one).
func (m *mastodon) enabled() bool { return m != nil && m.token != "" && m.instance != "" }

type status struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
	Content   string    `json:"content"`
}

// errRefused: Mastodon answered with a 4xx, so the post was certainly not made. Any other
// failure (timeout, 5xx, a broken answer) may hide a post that went out.
type errRefused struct{ code int }

func (e errRefused) Error() string { return fmt.Sprintf("mastodon refused the post (%d)", e.code) }

// post publishes text. key is the round's id: Mastodon keeps an idempotency key for an hour,
// so retrying an interrupted post returns the first one instead of posting twice.
func (m *mastodon) post(ctx context.Context, text, contentType, key, visibility string) (status, error) {
	var st status
	if !m.enabled() {
		return st, errors.New("posting is off (no token)")
	}
	form := url.Values{
		"status":       {text},
		"visibility":   {visibility},
		"content_type": {contentType},
		"language":     {"pt"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.instance+"/api/v1/statuses", strings.NewReader(form.Encode()))
	if err != nil {
		return st, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+m.token)
	req.Header.Set("Idempotency-Key", "updates-"+key)
	res, err := m.client.Do(req) // #nosec G704 -- the instance comes from the app's own config
	if err != nil {
		return st, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != http.StatusRequestTimeout {
		return st, errRefused{res.StatusCode}
	}
	if res.StatusCode != http.StatusOK {
		return st, fmt.Errorf("mastodon answered %d", res.StatusCode)
	}
	if err := json.Unmarshal(body, &st); err != nil || st.ID == "" {
		return st, errors.New("mastodon answered something unusable")
	}
	return st, nil
}

// deletePost removes a post of the official account (retracting a round, decision 0004).
// gone is true when the post no longer exists (404), which also counts as done: a delete
// repeated after a lost answer, or a post someone already removed by hand. Any other
// failure leaves the post in place and the round published, for a retry.
func (m *mastodon) deletePost(ctx context.Context, id string) (gone bool, err error) {
	if !m.enabled() {
		return false, errors.New("posting is off (no token)")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, m.instance+"/api/v1/statuses/"+url.PathEscape(id), nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+m.token)
	res, err := m.client.Do(req) // #nosec G704 -- the instance comes from the app's own config
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	switch {
	case res.StatusCode == http.StatusOK:
		return false, nil
	case res.StatusCode == http.StatusNotFound:
		return true, nil
	default:
		return false, fmt.Errorf("mastodon answered %d to the delete", res.StatusCode)
	}
}

// findPosted looks for a post of the official account that carries link (the round's page),
// among its latest 40: after an uncertain failure, the post may have gone out.
func (m *mastodon) findPosted(ctx context.Context, link string) (status, bool, error) {
	var none status
	if !m.enabled() || link == "" {
		return none, false, nil
	}
	var me struct {
		ID string `json:"id"`
	}
	if err := m.getJSONAuth(ctx, "/api/v1/accounts/verify_credentials", &me); err != nil {
		return none, false, err
	}
	var sts []status
	if err := m.getJSONAuth(ctx, "/api/v1/accounts/"+url.PathEscape(me.ID)+"/statuses?limit=40&exclude_replies=true&exclude_reblogs=true", &sts); err != nil {
		return none, false, err
	}
	for _, s := range sts {
		if containsLink(s.Content, link) {
			return s, true, nil
		}
	}
	return none, false, nil
}

func (m *mastodon) getJSONAuth(ctx context.Context, path string, v any) error {
	return m.getJSONWith(ctx, path, v, "Bearer "+m.token)
}

// timeline reads every public post of an account, newest first, without replies and boosts.
func (m *mastodon) timeline(ctx context.Context, acct string) ([]status, error) {
	var acc struct {
		ID string `json:"id"`
	}
	if err := m.getJSON(ctx, "/api/v1/accounts/lookup?acct="+url.QueryEscape(acct), &acc); err != nil {
		return nil, fmt.Errorf("lookup %s: %w", acct, err)
	}
	var out []status
	seen := map[string]bool{}
	maxID := ""
	for page := 0; page < 100; page++ { // 4000 posts at most: a guard against a loop
		q := "/api/v1/accounts/" + url.PathEscape(acc.ID) + "/statuses?limit=40&exclude_replies=true&exclude_reblogs=true"
		if maxID != "" {
			q += "&max_id=" + url.QueryEscape(maxID)
		}
		var batch []status
		if err := m.getJSON(ctx, q, &batch); err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		for _, s := range batch {
			if !seen[s.ID] {
				seen[s.ID] = true
				out = append(out, s)
			}
		}
		maxID = batch[len(batch)-1].ID
	}
	return out, nil
}

func (m *mastodon) getJSON(ctx context.Context, path string, v any) error {
	return m.getJSONWith(ctx, path, v, "")
}

func (m *mastodon) getJSONWith(ctx context.Context, path string, v any, authz string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.instance+path, nil)
	if err != nil {
		return err
	}
	if authz != "" {
		req.Header.Set("Authorization", authz)
	}
	res, err := m.client.Do(req) // #nosec G704 -- the instance comes from the app's own config
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d", m.instance, res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(v)
}

// containsLink finds link in a post's HTML as a whole id: ".../r/2026-11-22-10" must not
// match a post of ".../r/2026-11-22-100".
func containsLink(content, link string) bool {
	for i := 0; ; {
		j := strings.Index(content[i:], link)
		if j < 0 {
			return false
		}
		end := i + j + len(link)
		if end == len(content) || (content[end] < '0' || content[end] > '9') && content[end] != '-' {
			return true
		}
		i = end
	}
}

// accountRE is a Mastodon account's name, without the instance.
var accountRE = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)

// accountLink is the posting account as the footer shows it, and its page.
func accountLink(instance, account string) (string, string) {
	host, ok := strings.CutPrefix(instance, "https://")
	if account == "" || !ok {
		return "", ""
	}
	return "@" + account + "@" + host, instance + "/@" + account
}
