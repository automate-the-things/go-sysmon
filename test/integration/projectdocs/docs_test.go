// Copyright (c) 2026 Jeremy Hahn
// Copyright (c) 2026 Automate The Things, LLC
//
// This file is part of go-sysmon.
//
// go-sysmon is dual-licensed:
//
// 1. GNU Affero General Public License v3.0 (AGPL-3.0)
//    See LICENSE file or visit https://www.gnu.org/licenses/agpl-3.0.html
//
// 2. Commercial License
//    Contact licensing@automatethethings.com for commercial licensing options.

//go:build integration

// Package projectdocs proves the project-docs row of docs/SPEC.md: the
// project carries docs/SPEC.md, a ROADMAP.md that agrees with it, and a
// feature folder for every feature that is not merely planned.
//
// It reads the documents from the working tree, so `make
// integration-test-project-docs` runs it on the host. The devcontainer's
// .dockerignore drops docs/, so inside it the suite skips.
package projectdocs

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	statusShipped    = "shipped"
	statusInProgress = "in progress"
	statusPlanned    = "planned"
	statusFuture     = "future"
)

// feature is one row of the SPEC.md Features table.
type feature struct {
	name, status, requirements, detail string
}

// roadmapItem is one `- **feature** — ... — status` line of ROADMAP.md.
type roadmapItem struct {
	section, feature, status, line string
}

// repoRoot walks up from the test's directory to the module root.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test directory")
		}
		dir = parent
	}
}

// docsRoot is the module root, skipping the test where docs/ was not shipped.
func docsRoot(t *testing.T) string {
	t.Helper()
	root := repoRoot(t)
	if _, err := os.Stat(filepath.Join(root, "docs")); os.IsNotExist(err) {
		t.Skip("docs/ is not in this tree (the devcontainer drops it); run make integration-test-project-docs")
	}
	return root
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("the project must carry %s: %v", path, err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Errorf("closing %s: %v", path, err)
		}
	}()
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}

// parseFeatures reads the Features table of SPEC.md.
func parseFeatures(t *testing.T, lines []string) []feature {
	t.Helper()
	var out []feature
	in := false
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "## "):
			in = l == "## Features"
			continue
		case !in || !strings.HasPrefix(l, "|"):
			continue
		}
		cells := strings.Split(strings.Trim(l, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if len(cells) != 4 {
			t.Errorf("SPEC.md Features row has %d cells, want 4: %s", len(cells), l)
			continue
		}
		if cells[0] == "Feature" || strings.HasPrefix(cells[0], "---") {
			continue
		}
		out = append(out, feature{name: cells[0], status: cells[1], requirements: cells[2], detail: cells[3]})
	}
	if len(out) == 0 {
		t.Fatal("SPEC.md has no ## Features table")
	}
	return out
}

var roadmapLine = regexp.MustCompile(`^- \*\*([a-z0-9-]+)\*\* — (.+) — ([^—]+)$`)

// parseRoadmap reads every feature line of ROADMAP.md with its section.
func parseRoadmap(t *testing.T, lines []string) []roadmapItem {
	t.Helper()
	var out []roadmapItem
	section := ""
	for _, l := range lines {
		if strings.HasPrefix(l, "## ") {
			section = strings.TrimPrefix(l, "## ")
			continue
		}
		if !strings.HasPrefix(l, "- **") {
			continue
		}
		m := roadmapLine.FindStringSubmatch(l)
		if m == nil {
			t.Errorf("ROADMAP.md line is not `- **feature** — what — ref — status`: %s", l)
			continue
		}
		status := strings.TrimSpace(m[3])
		if i := strings.IndexByte(status, ' '); i > 0 {
			status = status[:i] // "blocked on X" -> "blocked"
		}
		out = append(out, roadmapItem{section: section, feature: m[1], status: status, line: l})
	}
	return out
}

func load(t *testing.T) (string, []feature, []roadmapItem) {
	t.Helper()
	root := docsRoot(t)
	features := parseFeatures(t, readLines(t, filepath.Join(root, "docs", "SPEC.md")))
	items := parseRoadmap(t, readLines(t, filepath.Join(root, "ROADMAP.md")))
	return root, features, items
}

func TestSpecFeaturesAreWellFormed(t *testing.T) {
	_, features, _ := load(t)
	seen := map[string]bool{}
	for _, f := range features {
		if seen[f.name] {
			t.Errorf("SPEC.md lists feature %q twice", f.name)
		}
		seen[f.name] = true
		switch f.status {
		case statusShipped, statusInProgress, statusPlanned, statusFuture:
		default:
			t.Errorf("SPEC.md feature %q has status %q, want shipped, in progress, planned or future", f.name, f.status)
		}
		if f.requirements == "" {
			t.Errorf("SPEC.md feature %q has no requirements", f.name)
		}
	}
	if !seen["project-docs"] {
		t.Error("SPEC.md must carry the project-docs row")
	}
}

// detailPaths matches each repository path a Detail cell names.
var detailPaths = regexp.MustCompile(`[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*/?`)

func TestEveryFeatureHasAFolder(t *testing.T) {
	root, features, _ := load(t)
	for _, f := range features {
		if f.status == statusPlanned || f.status == statusFuture {
			continue // nothing is built yet, so there is nothing to document
		}
		if f.detail == "" || f.detail == "none" {
			t.Errorf("SPEC.md feature %q (%s) names no feature folder in its Detail cell", f.name, f.status)
			continue
		}
		for _, p := range detailPaths.FindAllString(f.detail, -1) {
			if !strings.Contains(p, "/") {
				t.Errorf("SPEC.md feature %q Detail %q is not a repository path", f.name, p)
				continue
			}
			info, err := os.Stat(filepath.Join(root, p))
			switch {
			case err != nil:
				t.Errorf("SPEC.md feature %q Detail %q does not exist: %v", f.name, p, err)
			case strings.HasSuffix(p, "/") && !info.IsDir():
				t.Errorf("SPEC.md feature %q Detail %q is not a folder", f.name, p)
			case info.IsDir():
				mds, err := filepath.Glob(filepath.Join(root, p, "*.md"))
				if err != nil {
					t.Errorf("SPEC.md feature %q folder %q: %v", f.name, p, err)
				} else if len(mds) == 0 {
					t.Errorf("SPEC.md feature %q folder %q holds no document", f.name, p)
				}
			}
		}
	}
}

func TestRoadmapAgreesWithSpec(t *testing.T) {
	_, features, items := load(t)
	if len(items) == 0 {
		t.Fatal("ROADMAP.md lists no feature lines")
	}
	byName := map[string]feature{}
	for _, f := range features {
		byName[f.name] = f
	}
	lines := map[string][]roadmapItem{}
	for _, it := range items {
		if _, ok := byName[it.feature]; !ok {
			t.Errorf("ROADMAP.md names feature %q, which SPEC.md does not list: %s", it.feature, it.line)
			continue
		}
		switch it.section {
		case "Complete", "Now", "Next", "Later", "Future":
		default:
			t.Errorf("ROADMAP.md feature line under unknown section %q: %s", it.section, it.line)
		}
		if it.section == "Complete" && it.status != "done" {
			t.Errorf("ROADMAP.md Complete line is not done: %s", it.line)
		}
		lines[it.feature] = append(lines[it.feature], it)
	}
	for _, f := range features {
		var done, open, inNow, ahead, inFuture, complete int
		for _, it := range lines[f.name] {
			if it.status == "done" {
				done++
			} else {
				open++
				if it.section == "Now" {
					inNow++
				}
			}
			switch it.section {
			case "Next", "Later", "Future":
				ahead++
				if it.section == "Future" {
					inFuture++
				}
			case "Complete":
				complete++
			}
		}
		switch f.status {
		case statusShipped:
			if done == 0 || open > 0 {
				t.Errorf("SPEC.md feature %q is shipped, but ROADMAP.md has %d done and %d open lines for it", f.name, done, open)
			}
		case statusInProgress:
			if inNow == 0 {
				t.Errorf("SPEC.md feature %q is in progress, but ROADMAP.md has no open line for it under Now", f.name)
			}
		case statusPlanned:
			if ahead == 0 || complete > 0 {
				t.Errorf("SPEC.md feature %q is planned, but ROADMAP.md has %d lines ahead (Next, Later, Future) and %d complete", f.name, ahead, complete)
			}
		case statusFuture:
			if inFuture == 0 || complete > 0 {
				t.Errorf("SPEC.md feature %q is future, but ROADMAP.md has %d lines under Future and %d complete", f.name, inFuture, complete)
			}
		}
	}
}

func TestDocumentsLinkEachOther(t *testing.T) {
	root := docsRoot(t)
	spec := strings.Join(readLines(t, filepath.Join(root, "docs", "SPEC.md")), "\n")
	roadmap := strings.Join(readLines(t, filepath.Join(root, "ROADMAP.md")), "\n")
	if !strings.Contains(spec, "(../ROADMAP.md)") {
		t.Error("docs/SPEC.md does not link ../ROADMAP.md")
	}
	if !strings.Contains(roadmap, "(docs/SPEC.md)") {
		t.Error("ROADMAP.md does not link docs/SPEC.md")
	}
}
