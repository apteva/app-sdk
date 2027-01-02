package agentsystem

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/apteva/app-sdk/agentsystem/transport"

	"net/http"
	"net/url"
	"strings"
)

// Client uses the operator HTTP API. The caller supplies an authenticated
// transport. This does not grant sidecars operator credentials.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	Token   string `json:"-" yaml:"-"`
}
type VersionInfo struct {
	Revision  int    `json:"revision"`
	Author    int64  `json:"author"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"created_at"`
}
type Change struct {
	Before map[string]any `json:"before,omitempty"`
	After  map[string]any `json:"after,omitempty"`
	Action string         `json:"action"`
	Target string         `json:"target"`
	Fields []string       `json:"fields,omitempty"`
}
type Request struct {
	KeepProjectName bool   `json:"keep_project_name,omitempty"`
	Document        string `json:"document,omitempty"`
	Restore         int    `json:"restore,omitempty"`
	Base            int    `json:"base,omitempty"`
	Plan            string `json:"plan,omitempty"`
}
type Snapshot struct {
	// AgentIDs associates portable keys with live instances in this project only.
	AgentIDs map[string]int64 `json:"agent_ids,omitempty"`
	Revision int              `json:"revision"`
	// TestsVersion counts changes to scenarios and evaluations separately.
	TestsVersion int      `json:"tests_version"`
	Definition   System   `json:"definition"`
	YAML         string   `json:"yaml"`
	Warnings     []string `json:"warnings,omitempty"`
}
type Plan struct {
	CanApply bool     `json:"can_apply"`
	Base     int      `json:"base"`
	Plan     string   `json:"plan"`
	Changes  []Change `json:"changes"`
	Warnings []string `json:"warnings,omitempty"`
	Problems []string `json:"problems,omitempty"`
}

func (c Client) call(ctx context.Context, p, op string, in, out any) error {
	if p == "" || p == "." || p == ".." || strings.ContainsAny(p, "/\\") {
		return fmt.Errorf("invalid project")
	}
	if c.Token != "" {
		u, err := url.Parse(c.BaseURL)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
			return fmt.Errorf("bearer credentials require HTTPS or loopback")
		}
	}
	data, err := transport.Request(ctx, c.HTTP, c.BaseURL, c.Token, "/"+url.PathEscape(p)+"/system"+op, in)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}
func (c Client) Export(ctx context.Context, p string) (v Snapshot, e error) {
	e = c.call(ctx, p, "", nil, &v)
	return
}
func (c Client) Versions(ctx context.Context, p string) (v []VersionInfo, e error) {
	e = c.call(ctx, p, "/versions", nil, &v)
	return
}
func (c Client) Version(ctx context.Context, p string, n int) (v Snapshot, e error) {
	e = c.call(ctx, p, fmt.Sprintf("/versions/%d", n), nil, &v)
	return
}
func (c Client) Validate(ctx context.Context, p string, r Request) (v Plan, e error) {
	e = c.call(ctx, p, "/validate", r, &v)
	return
}
func (c Client) Diff(ctx context.Context, p string, r Request) (v Plan, e error) {
	e = c.call(ctx, p, "/diff", r, &v)
	return
}
func (c Client) Apply(ctx context.Context, p string, r Request) (v Snapshot, e error) {
	e = c.call(ctx, p, "/apply", r, &v)
	return
}
func (c Client) Restore(ctx context.Context, p string, n int, plan Plan) (Snapshot, error) {
	return c.Apply(ctx, p, Request{Restore: n, Base: plan.Base, Plan: plan.Plan})
}
