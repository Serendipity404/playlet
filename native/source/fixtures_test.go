package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

type sourceFixture struct {
	Cookies  map[string]string
	Requests fixtureTransport
	Tests    []struct {
		Name, Action string
		Params       json.RawMessage
		ExpectError  bool
		ExpectCode   string
		Assert       string
	}
}

type fixtureTransport []fixtureRule

type fixtureRule struct {
	Method, URL, Match, Flags string
	Status                    int
	Headers                   map[string]any
	Body                      json.RawMessage
	Error                     string
}

func (rule fixtureRule) matches(req *http.Request) (bool, error) {
	if rule.Method != "" && !strings.EqualFold(rule.Method, req.Method) {
		return false, nil
	}
	url := req.URL.String()
	if rule.URL != "" {
		return rule.URL == url, nil
	}
	if rule.Match == "" {
		return false, nil
	}
	// The harness uses JavaScript regular expressions and flags.
	vm := goja.New()
	pattern, err := vm.New(vm.Get("RegExp"), vm.ToValue(rule.Match), vm.ToValue(rule.Flags))
	if err != nil {
		return false, err
	}
	test, _ := goja.AssertFunction(pattern.Get("test"))
	matched, err := test(pattern, vm.ToValue(url))
	if err != nil {
		return false, err
	}
	return matched.ToBoolean(), nil
}

func (rule fixtureRule) response(req *http.Request) (*http.Response, error) {
	if rule.Error != "" {
		return nil, errors.New(rule.Error)
	}
	status := rule.Status
	if status == 0 {
		status = http.StatusOK
	}
	headers := make(http.Header)
	for key, value := range rule.Headers {
		if values, ok := value.([]any); ok {
			for _, v := range values {
				headers.Add(key, fmt.Sprint(v))
			}
		} else {
			headers.Set(key, fmt.Sprint(value))
		}
	}
	var body bytes.Buffer
	switch {
	case len(rule.Body) == 0 || string(rule.Body) == "null":
		body.WriteString(`""`)
	case rule.Body[0] == '"':
		var text string
		if err := json.Unmarshal(rule.Body, &text); err != nil {
			return nil, err
		}
		body.WriteString(text)
	default:
		if err := json.Compact(&body, rule.Body); err != nil {
			return nil, err
		}
	}
	return &http.Response{Request: req, StatusCode: status, Header: headers, Body: io.NopCloser(&body)}, nil
}

func (rules fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	for _, rule := range rules {
		matched, err := rule.matches(req)
		if err != nil {
			return nil, err
		}
		if matched {
			return rule.response(req)
		}
	}
	return nil, fmt.Errorf("fixture missing for %s %s", req.Method, req.URL)
}

func TestSourceFixtures(t *testing.T) {
	root := filepath.Join("..", "..", "..", "playlet-sources")
	if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
		t.Skip("sibling playlet-sources repository is missing")
	} else if err != nil {
		t.Fatal(err)
	}
	modules, err := filepath.Glob(filepath.Join(root, "modules", "*", "*", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(modules) != 21 {
		t.Fatalf("found %d source modules, expected 21", len(modules))
	}
	for _, path := range modules {
		dir := filepath.Dir(path)
		name := filepath.Base(dir)
		t.Run(name, func(t *testing.T) {
			read := func(path string) []byte {
				t.Helper()
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			manifest, err := ParseManifest(read(path))
			if err != nil {
				t.Fatal(err)
			}
			var fixture sourceFixture
			if err := json.Unmarshal(read(filepath.Join(root, "tests", "fixtures", name+".json")), &fixture); err != nil {
				t.Fatal(err)
			}
			if len(fixture.Tests) == 0 {
				t.Fatal("fixture has no action tests")
			}
			rt, err := NewRuntime(manifest, string(read(filepath.Join(dir, "main.js"))), newTestNet(t), 0)
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Close()
			rt.client.Transport = fixture.Requests
			maps.Copy(rt.cookies, fixture.Cookies)
			// Keep the harness order and share module state across actions.
			for _, tc := range fixture.Tests {
				t.Run(tc.Name, func(t *testing.T) {
					definition := rt.vm.Get("__playlet_definition").ToObject(rt.vm)
					if _, ok := goja.AssertFunction(definition.Get(tc.Action)); !ok {
						t.Fatalf("missing callback %s", tc.Action)
					}
					if tc.Params == nil {
						tc.Params = json.RawMessage(`{}`)
					}
					data, err := rt.Call(context.Background(), tc.Action, tc.Params)
					if tc.ExpectError {
						if _, ok := errors.AsType[*SourceError](err); !ok {
							t.Fatalf("%s: expected module error, got %v", tc.Action, err)
						}
						if tc.ExpectCode != "" {
							var sourceErr *SourceError
							if !errors.As(err, &sourceErr) || sourceErr.Code != tc.ExpectCode {
								t.Fatalf("%s: expected code %s, got %v", tc.Action, tc.ExpectCode, err)
							}
						}
						return
					}
					if err != nil {
						t.Fatalf("%s: %v", tc.Action, err)
					}
					if tc.Assert != "" {
						// Run the fixture's subset checks without exposing the host bridge.
						vm := goja.New()
						if err := vm.Set("raw", string(data)); err != nil {
							t.Fatal(err)
						}
						if _, err := vm.RunString("(function(data) {\n\"use strict\";\n" + tc.Assert + "\n})(JSON.parse(raw))"); err != nil {
							t.Fatalf("%s: %v", tc.Action, err)
						}
					}
				})
			}
		})
	}
}
