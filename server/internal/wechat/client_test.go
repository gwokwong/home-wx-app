package wechat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"familyhandover/internal/config"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func jsonResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func TestMsgSecCheckRequiresExplicitPass(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"result":{"suggest":"pass"}}`, true},
		{`{"result":{"suggest":"risky"}}`, false},
		{`{"result":{"suggest":"review"}}`, false},
		{`{}`, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			c := New(&config.Config{}, nil, nil)
			c.tok, c.exp = "token", time.Now().Add(time.Hour)
			c.http.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
				var payload struct {
					Scene, Version  int
					Openid, Content string
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				if payload.Scene != 2 || payload.Version != 2 || payload.Openid != "user" || payload.Content != "测试内容" {
					t.Fatalf("incorrect security payload: %+v", payload)
				}
				return jsonResponse(tc.body), nil
			})
			got, err := c.MsgSecCheck(context.Background(), "user", "测试内容")
			if err != nil || got != tc.want {
				t.Fatalf("pass=%v error=%v want=%v", got, err, tc.want)
			}
		})
	}
}

func TestInvalidAccessTokenRefreshesBeforeRetry(t *testing.T) {
	c := New(&config.Config{}, nil, nil)
	c.tok, c.exp = "invalid-token", time.Now().Add(time.Hour)
	requests := 0
	c.http.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		switch requests {
		case 1:
			if r.URL.Query().Get("access_token") != "invalid-token" {
				t.Fatal("missing initial token")
			}
			return jsonResponse(`{"errcode":40001,"errmsg":"invalid token"}`), nil
		case 2:
			if r.URL.Path != "/cgi-bin/token" {
				t.Fatal("must fetch a new token before retry")
			}
			return jsonResponse(`{"access_token":"fresh-token","expires_in":7200}`), nil
		default:
			if r.URL.Query().Get("access_token") != "fresh-token" {
				t.Fatal("retried with invalid token")
			}
			return jsonResponse(`{"result":{"suggest":"pass"}}`), nil
		}
	})
	pass, err := c.MsgSecCheck(context.Background(), "user", "测试内容")
	if err != nil || !pass || requests != 3 {
		t.Fatalf("pass=%v error=%v requests=%d", pass, err, requests)
	}
}
