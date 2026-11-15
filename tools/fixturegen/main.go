// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Command fixturegen renders HTML layout fixtures in headless Chrome/Chromium
// and records the resulting box geometry tree as canonical JSON files
// (<fixture>.expected.json) for ntlayout's conformance test suite.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type expectedEdges struct {
	Top    float32 `json:"top"`
	Right  float32 `json:"right"`
	Bottom float32 `json:"bottom"`
	Left   float32 `json:"left"`
}

type expectedNode struct {
	ID             string         `json:"id,omitempty"`
	X              float32        `json:"x"`
	Y              float32        `json:"y"`
	Width          float32        `json:"width"`
	Height         float32        `json:"height"`
	ClientWidth    float32        `json:"client_width"`
	ClientHeight   float32        `json:"client_height"`
	ScrollWidth    float32        `json:"scroll_width"`
	ScrollHeight   float32        `json:"scroll_height"`
	ScrollbarWidth float32        `json:"scrollbar_width,omitempty"`
	Padding        expectedEdges  `json:"padding"`
	Border         expectedEdges  `json:"border"`
	Children       []expectedNode `json:"children,omitempty"`
}

type expectedFixture struct {
	Fixture string       `json:"fixture"`
	Root    expectedNode `json:"root"`
}

var dataOutRe = regexp.MustCompile(`data-fixture-out="([^"]*)"`)

func main() {
	dir := flag.String("dir", "fixtures", "directory containing *.html fixtures")
	chromeFlag := flag.String("chrome", "", "path to Chrome/Chromium binary (auto-detected if empty)")
	flag.Parse()

	chromeBin, err := findChrome(*chromeFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fixturegen: %v\n", err)
		os.Exit(1)
	}

	entries, err := os.ReadDir(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fixturegen: read %s: %v\n", *dir, err)
		os.Exit(1)
	}

	var htmlFiles []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".html") {
			htmlFiles = append(htmlFiles, filepath.Join(*dir, e.Name()))
		}
	}
	slices.Sort(htmlFiles)
	if len(htmlFiles) == 0 {
		fmt.Fprintf(os.Stderr, "fixturegen: no .html files found in %s\n", *dir)
		os.Exit(1)
	}

	results, err := renderBatchInChrome(chromeBin, htmlFiles)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fixturegen: %v\n", err)
		os.Exit(1)
	}

	for _, path := range htmlFiles {
		base := strings.TrimSuffix(filepath.Base(path), ".html")
		node, ok := results[base]
		if !ok {
			fmt.Fprintf(os.Stderr, "fixturegen: missing output for %s\n", base)
			os.Exit(1)
		}
		out := expectedFixture{
			Fixture: base,
			Root:    node,
		}
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "fixturegen: marshal %s: %v\n", base, err)
			os.Exit(1)
		}
		data = append(data, '\n')
		outPath := filepath.Join(*dir, base+".expected.json")
		if err := os.WriteFile(outPath, data, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "fixturegen: write %s: %v\n", outPath, err)
			os.Exit(1)
		}
		fmt.Printf("generated %s\n", outPath)
	}
}

func findChrome(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if env := os.Getenv("CHROME_BIN"); env != "" {
		return env, nil
	}
	candidates := []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
	}
	for _, c := range candidates {
		if filepath.IsAbs(c) {
			if st, err := os.Stat(c); err == nil && !st.IsDir() {
				return c, nil
			}
			continue
		}
		if p, err := exec.LookPath(c); err == nil {
			return p, nil
		}
	}
	return "", errors.New("could not find Chrome/Chromium binary; pass -chrome or set CHROME_BIN")
}

const baseCSS = `
html, body {
  margin: 0;
  padding: 0;
  width: 1000px;
  height: 800px;
  font-family: monospace;
  font-size: 10px;
  line-height: 10px;
}
*, *::before, *::after {
  box-sizing: border-box;
}
[data-words] {
  font-size: 0 !important;
  line-height: 0 !important;
}
[data-words] > span.w {
  display: inline-block;
  vertical-align: baseline;
}
.sc12::-webkit-scrollbar {
  width: 12px;
  height: 12px;
  background: #eee;
}
.sc12::-webkit-scrollbar-thumb,
.sc12::-webkit-scrollbar-track,
.sc12::-webkit-scrollbar-corner {
  background: #ccc;
}
`

func renderBatchInChrome(chromeBin string, files []string) (map[string]expectedNode, error) {
	type fixtureInput struct {
		Name string `json:"name"`
		HTML string `json:"html"`
	}
	var inputs []fixtureInput
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(filepath.Base(f), ".html")
		fullHTML := "<!doctype html><html><head><meta charset=\"utf-8\"><style>" + baseCSS + "</style></head><body>" + string(raw) + "</body></html>"
		inputs = append(inputs, fixtureInput{Name: name, HTML: fullHTML})
	}
	inputsJSON, err := json.Marshal(inputs)
	if err != nil {
		return nil, err
	}

	var harness strings.Builder
	harness.WriteString("<!doctype html><html><head><meta charset=\"utf-8\"><style>body{margin:0;padding:0}iframe{border:0;width:1000px;height:800px;display:block}</style></head><body>\n")
	harness.WriteString("<script>\nconst FIXTURES = ")
	harness.Write(inputsJSON)
	harness.WriteString(";\n")
	harness.WriteString(`
function expandWords(doc) {
  for (const el of doc.querySelectorAll('[data-words]')) {
    const spec = el.getAttribute('data-words').trim();
    if (!spec) continue;
    const parts = spec.split(',');
    parts.forEach((part, idx) => {
      if (idx > 0) el.appendChild(doc.createTextNode(' '));
      const [dims, baseStr] = part.trim().split('@');
      const [w, h] = dims.split('x').map(Number);
      const sp = doc.createElement('span');
      sp.className = 'w';
      sp.dataset.measureSpan = '1';
      sp.style.width = w + 'px';
      sp.style.height = h + 'px';
      if (baseStr !== undefined) {
        const b = Number(baseStr);
        const strut = doc.createElement('div');
        strut.dataset.measureSpan = '1';
        strut.style.width = w + 'px';
        strut.style.height = b + 'px';
        strut.style.lineHeight = b + 'px';
        strut.style.fontSize = '0px';
        const marker = doc.createElement('span');
        marker.dataset.measureSpan = '1';
        marker.style.display = 'inline-block';
        marker.style.width = '0px';
        marker.style.height = b + 'px';
        strut.appendChild(marker);
        sp.appendChild(strut);
      }
      el.appendChild(sp);
    });
  }
}

function num(px) {
  const v = parseFloat(px);
  return Number.isFinite(v) ? Math.round(v * 1000) / 1000 : 0;
}

function round3(v) {
  return Math.round(v * 1000) / 1000;
}

function extractNode(el, parentRect) {
  const r = el.getBoundingClientRect();
  const cs = el.ownerDocument.defaultView.getComputedStyle(el);
  const isNone = cs.display === 'none';
  const x = isNone ? 0 : round3(r.left - parentRect.left);
  const y = isNone ? 0 : round3(r.top - parentRect.top);
  const w = isNone ? 0 : round3(r.width);
  const h = isNone ? 0 : round3(r.height);
  const bTop = isNone ? 0 : num(cs.borderTopWidth);
  const bRight = isNone ? 0 : num(cs.borderRightWidth);
  const bBottom = isNone ? 0 : num(cs.borderBottomWidth);
  const bLeft = isNone ? 0 : num(cs.borderLeftWidth);
  const sbW = isNone ? 0 : Math.max(0, round3(w - el.clientWidth - bLeft - bRight));
  const node = {
    id: el.id || '',
    x: x,
    y: y,
    width: w,
    height: h,
    client_width: isNone ? 0 : round3(el.clientWidth),
    client_height: isNone ? 0 : round3(el.clientHeight),
    scroll_width: isNone ? 0 : round3(el.scrollWidth),
    scroll_height: isNone ? 0 : round3(el.scrollHeight),
    scrollbar_width: sbW,
    padding: {
      top: isNone ? 0 : num(cs.paddingTop),
      right: isNone ? 0 : num(cs.paddingRight),
      bottom: isNone ? 0 : num(cs.paddingBottom),
      left: isNone ? 0 : num(cs.paddingLeft),
    },
    border: {
      top: bTop,
      right: bRight,
      bottom: bBottom,
      left: bLeft,
    },
    children: []
  };
  for (const ch of el.children) {
    if (ch.dataset && ch.dataset.measureSpan === '1') continue;
    node.children.push(extractNode(ch, isNone ? {left: 0, top: 0} : r));
  }
  if (node.children.length === 0) delete node.children;
  return node;
}

function runAll() {
  const out = {};
  for (const item of FIXTURES) {
    const frame = document.createElement('iframe');
    document.body.appendChild(frame);
    const doc = frame.contentDocument;
    doc.open();
    doc.write(item.html);
    doc.close();
    expandWords(doc);
    doc.body.offsetHeight;
    const root = doc.getElementById('root') || doc.body.firstElementChild;
    const bodyRect = doc.body.getBoundingClientRect();
    out[item.name] = extractNode(root, bodyRect);
  }
  document.body.setAttribute('data-fixture-out', JSON.stringify(out));
}
runAll();
</script></body></html>`)

	tmpFile, err := os.CreateTemp("", "ntlayout-fixturegen-*.html")
	if err != nil {
		return nil, err
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if _, err := tmpFile.WriteString(harness.String()); err != nil {
		tmpFile.Close()
		return nil, err
	}
	if err := tmpFile.Close(); err != nil {
		return nil, err
	}

	cmd := exec.Command(
		chromeBin,
		"--headless=new",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--hide-scrollbars=false",
		"--disable-features=OverlayScrollbars",
		"--window-size=1200,900",
		"--dump-dom",
		"file://"+tmpPath,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("chrome failed: %w\nstderr: %s", err, stderr.String())
	}

	m := dataOutRe.FindStringSubmatch(stdout.String())
	if m == nil {
		return nil, fmt.Errorf("data-fixture-out attribute not found in Chrome DOM dump")
	}
	jsonText := html.UnescapeString(m[1])
	var parsed map[string]expectedNode
	if err := json.Unmarshal([]byte(jsonText), &parsed); err != nil {
		return nil, fmt.Errorf("unmarshal Chrome output: %w", err)
	}
	return parsed, nil
}
