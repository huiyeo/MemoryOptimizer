package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var (
	adrFileNameRe = regexp.MustCompile(`^(\d{4})-.*\.md$`)
	adrRefRe      = regexp.MustCompile(`ADR-(\d{4})`)
	adrAmendRe    = regexp.MustCompile(`(?:修订|推翻|Contradicts)\s*(?:\[)?ADR-(\d{4})`)
	readmeJSONRe  = regexp.MustCompile("默认配置示例：\\s*```json\\s*([\\s\\S]*?)\\s*```")
)

func requireRepoRoot(t *testing.T) {
	t.Helper()
	if _, err := os.Stat("go.mod"); err != nil {
		if os.IsNotExist(err) {
			t.Skip("repo root files unavailable outside source tree")
		}
		t.Fatalf("stat go.mod: %v", err)
	}
}

func TestReadmeDefaultConfigMatchesCode(t *testing.T) {
	requireRepoRoot(t)

	raw, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	m := readmeJSONRe.FindSubmatch(raw)
	if len(m) < 2 {
		t.Fatalf("default config JSON block not found in README.md after 默认配置示例：")
	}

	var got map[string]any
	if err := json.Unmarshal(m[1], &got); err != nil {
		t.Fatalf("unmarshal README default config JSON: %v", err)
	}

	defBytes, err := json.Marshal(DefaultConfig())
	if err != nil {
		t.Fatalf("marshal DefaultConfig(): %v", err)
	}
	var want map[string]any
	if err := json.Unmarshal(defBytes, &want); err != nil {
		t.Fatalf("unmarshal DefaultConfig() JSON: %v", err)
	}

	if reflect.DeepEqual(got, want) {
		return
	}

	keys := make(map[string]struct{}, len(got)+len(want))
	for k := range got {
		keys[k] = struct{}{}
	}
	for k := range want {
		keys[k] = struct{}{}
	}
	sortedKeys := make([]string, 0, len(keys))
	for k := range keys {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Strings(sortedKeys)

	for _, k := range sortedKeys {
		gv, gok := got[k]
		wv, wok := want[k]
		switch {
		case !gok:
			t.Errorf("README.md missing key %q (DefaultConfig=%v)", k, wv)
		case !wok:
			t.Errorf("README.md has extra key %q (value=%v)", k, gv)
		case !reflect.DeepEqual(gv, wv):
			t.Errorf("README.md key %q = %v, DefaultConfig = %v", k, gv, wv)
		}
	}
}

func extractADRStatusSection(content string) (status string, rest string) {
	lines := strings.Split(content, "\n")
	start := -1
	end := len(lines)
	for i, line := range lines {
		if strings.TrimSpace(line) == "## 状态" {
			start = i + 1
			continue
		}
		if start >= 0 && i >= start && strings.HasPrefix(line, "## ") {
			end = i
			break
		}
	}
	if start < 0 {
		return "", content
	}
	status = strings.Join(lines[start:end], "\n")
	restLines := make([]string, 0, len(lines)-(end-start))
	restLines = append(restLines, lines[:start]...)
	restLines = append(restLines, lines[end:]...)
	return status, strings.Join(restLines, "\n")
}

func TestADRStatusBacklinks(t *testing.T) {
	requireRepoRoot(t)

	entries, err := os.ReadDir(filepath.Join("docs", "adr"))
	if err != nil {
		t.Fatalf("read docs/adr: %v", err)
	}

	type adrDoc struct {
		id         string
		name       string
		status     string
		rest       string
		statusRefs map[string]bool
	}
	docs := make(map[string]adrDoc)

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := adrFileNameRe.FindStringSubmatch(e.Name())
		if len(m) < 2 {
			continue
		}
		id := m[1]
		data, err := os.ReadFile(filepath.Join("docs", "adr", e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		status, rest := extractADRStatusSection(string(data))
		if status == "" {
			t.Errorf("%s missing ## 状态 section", e.Name())
		}
		refs := make(map[string]bool)
		for _, rm := range adrRefRe.FindAllStringSubmatch(status, -1) {
			if rm[1] != id {
				refs[rm[1]] = true
			}
		}
		docs[id] = adrDoc{
			id:         id,
			name:       e.Name(),
			status:     status,
			rest:       rest,
			statusRefs: refs,
		}
	}

	if len(docs) == 0 {
		t.Fatal("no ADR files found under docs/adr")
	}

	ids := make([]string, 0, len(docs))
	for id := range docs {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		doc := docs[id]
		for targetID := range doc.statusRefs {
			target, ok := docs[targetID]
			if !ok {
				t.Errorf("%s status references unknown ADR-%s", doc.name, targetID)
				continue
			}
			if !target.statusRefs[id] {
				t.Errorf("ADR-%s (%s) references ADR-%s in ## 状态, but ADR-%s (%s) does not link back to ADR-%s in ## 状态",
					id, doc.name, targetID, targetID, target.name, id)
			}
		}

		for _, line := range strings.Split(doc.rest, "\n") {
			if strings.Contains(line, "已被") {
				continue
			}
			for _, am := range adrAmendRe.FindAllStringSubmatch(line, -1) {
				targetID := am[1]
				if targetID == id {
					continue
				}
				if !doc.statusRefs[targetID] {
					t.Errorf("%s declares amendment of ADR-%s in body (%q), but ADR-%s is missing from ## 状态",
						doc.name, targetID, strings.TrimSpace(line), targetID)
				}
			}
		}
	}
}
