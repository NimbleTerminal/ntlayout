// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Command wall-of-screens loads trading-dashboard/dashboard.ntlayout.json
// unmodified, solves the 2D CSS Grid layout, projects all 7 dashboard panels
// onto 3D spatial surfaces (Cylinder, Plane, Billboard), rasterizes panel RGBA
// textures via ntlayout/px + nttypeset, and renders the 3D control-room scene
// via nt3d and ntpicture (Kitty graphics with half-block glyph fallback).
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"nimbleterminal.dev/nt3d"
	nt3dmath "nimbleterminal.dev/nt3d/math"
	"nimbleterminal.dev/ntpicture"
	"nimbleterminal.dev/nttypeset"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/examples/internal/dashspec"
	"nimbleterminal.dev/ntlayout/examples/internal/demohelp"
	"nimbleterminal.dev/ntlayout/px"
	"nimbleterminal.dev/ntlayout/spatial"
	"nimbleterminal.dev/ntlayout/spec"
	"nimbleterminal.dev/ntlayout/term"
)

type surfaceMode int

const (
	surfaceCylinder surfaceMode = iota
	surfacePlane
	surfaceBillboard
)

func (s surfaceMode) String() string {
	switch s {
	case surfacePlane:
		return "plane"
	case surfaceBillboard:
		return "billboard"
	default:
		return "cylinder"
	}
}

type wallEngine struct {
	tree       *ntlayout.ArenaTree
	root       ntlayout.NodeID
	nodeToSlot map[ntlayout.NodeID]string
	textures   map[string]*nt3d.Texture
	floorGeom  nt3d.Geometry
	renderer   nt3d.Renderer
}

func newWallEngine(ctx context.Context, rawSpec []byte, ppm float32) (*wallEngine, error) {
	doc, err := spec.ParseJSON(rawSpec)
	if err != nil {
		return nil, fmt.Errorf("parse spec: %w", err)
	}
	tree, root, slotMap, err := spec.BuildTree(doc)
	if err != nil {
		return nil, fmt.Errorf("build tree: %w", err)
	}
	if err := px.ValidateAndScaleTree(tree, root, px.UnitPolicy{PxPerCh: 10, PxPerRow: 20}); err != nil {
		return nil, fmt.Errorf("scale units: %w", err)
	}

	const layoutW, layoutH = 1600, 880
	if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](layoutW, layoutH), func(d ntlayout.Dimension, _ bool) float32 {
		if d.Unit == ntlayout.UnitCh {
			return d.Value * 10
		}
		if d.Unit == ntlayout.UnitRow {
			return d.Value * 20
		}
		return d.Value
	}); err != nil {
		return nil, fmt.Errorf("evaluate breakpoints: %w", err)
	}
	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(layoutW), ntlayout.Definite(layoutH)))

	nodeToSlot := make(map[ntlayout.NodeID]string, len(slotMap))
	for slot, ids := range slotMap {
		for _, id := range ids {
			nodeToSlot[id] = slot
		}
	}

	refCyl := spatial.Cylinder{
		Center:         spatial.Vec3{X: 0, Y: 0, Z: 0},
		Axis:           spatial.Vec3{X: 0, Y: 0, Z: 1},
		Forward:        spatial.Vec3{X: 0, Y: 1, Z: 0},
		Radius:         3.0,
		ArcRadians:     math.Pi * 0.62,
		UnitsPerMeter:  520,
		PixelsPerMeter: ppm,
		Concave:        true,
	}
	initialPlacements := spatial.ProjectSlots(tree, root, refCyl, nodeToSlot)

	eng, err := px.NewDefaultEngine()
	if err != nil {
		return nil, fmt.Errorf("nttypeset engine: %w", err)
	}

	textures := make(map[string]*nt3d.Texture, len(initialPlacements))
	for _, pl := range initialPlacements {
		panelRGBA, err := renderPanelTexture(ctx, eng, pl.Slot, pl.TexturePixels)
		if err != nil {
			return nil, fmt.Errorf("render panel %s: %w", pl.Slot, err)
		}
		tex, err := nt3d.NewTexture(panelRGBA)
		if err != nil {
			return nil, fmt.Errorf("nt3d texture %s: %w", pl.Slot, err)
		}
		textures[pl.Slot] = tex
	}

	return &wallEngine{
		tree:       tree,
		root:       root,
		nodeToSlot: nodeToSlot,
		textures:   textures,
		floorGeom:  buildReferenceFloor(-1.05),
		renderer:   nt3d.NewSoftwareRenderer(),
	}, nil
}

func (w *wallEngine) Close() {
	if w.renderer != nil {
		w.renderer.Close()
	}
}

func renderWallOfScreens(ctx context.Context, specPath string, width, height int) (*image.RGBA, []spatial.PanelPlacement, error) {
	raw, err := os.ReadFile(specPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read spec %s: %w", specPath, err)
	}
	eng, err := newWallEngine(ctx, raw, 220)
	if err != nil {
		return nil, nil, err
	}
	defer eng.Close()
	return eng.Render(surfaceCylinder, 0, 0, width, height, 220)
}

func (w *wallEngine) Render(mode surfaceMode, yaw, pitch float64, width, height int, ppm float32) (*image.RGBA, []spatial.PanelPlacement, error) {
	dist := 4.1
	camPos := nt3dmath.Vec3{
		X: float32(dist * math.Sin(yaw)),
		Y: float32(2.6 - dist*math.Cos(yaw)),
		Z: float32(0.35 + pitch),
	}
	lookTarget := nt3dmath.Vec3{X: 0, Y: 2.6, Z: -0.05}

	var surf spatial.Surface
	switch mode {
	case surfacePlane:
		surf = spatial.Plane{
			Center:         spatial.Vec3{X: 0, Y: 2.6, Z: 0},
			Right:          spatial.Vec3{X: 1, Y: 0, Z: 0},
			Up:             spatial.Vec3{X: 0, Y: 0, Z: 1},
			UnitsPerMeter:  520,
			PixelsPerMeter: ppm,
		}
	case surfaceBillboard:
		surf = spatial.Billboard{
			Origin:         spatial.Vec3{X: 0, Y: 2.6, Z: 0},
			CameraPos:      spatial.Vec3{X: camPos.X, Y: camPos.Y, Z: camPos.Z},
			Up:             spatial.Vec3{X: 0, Y: 0, Z: 1},
			UnitsPerMeter:  520,
			PixelsPerMeter: ppm,
		}
	default:
		surf = spatial.Cylinder{
			Center:         spatial.Vec3{X: 0, Y: 0, Z: 0},
			Axis:           spatial.Vec3{X: 0, Y: 0, Z: 1},
			Forward:        spatial.Vec3{X: 0, Y: 1, Z: 0},
			Radius:         3.0,
			ArcRadians:     math.Pi * 0.62,
			UnitsPerMeter:  520,
			PixelsPerMeter: ppm,
			Concave:        true,
		}
	}

	placements := spatial.ProjectSlots(w.tree, w.root, surf, w.nodeToSlot)

	scene := nt3d.NewScene()
	if _, err := scene.SetGeometry("__floor", w.floorGeom); err != nil {
		return nil, nil, err
	}
	for _, pl := range placements {
		tex := w.textures[pl.Slot]
		quad := buildUnitQuad(tex)
		id, err := scene.SetGeometry("panel_"+pl.Slot, quad)
		if err != nil {
			return nil, nil, err
		}
		if err := scene.SetTransform(id, nt3dmath.Mat4(pl.Transform)); err != nil {
			return nil, nil, err
		}
	}

	cam := nt3d.DefaultCamera().LookAt(camPos, lookTarget)
	cam.FOV = 52

	frm, err := scene.Frame(cam, width, height)
	if err != nil {
		return nil, nil, err
	}
	frm.Complete = true
	frm.Background = color.RGBA{R: 6, G: 10, B: 20, A: 255}
	frm.Lighting = nt3d.Lighting{
		Ambient: nt3d.Ambient{
			Sky:       color.RGBA{R: 210, G: 225, B: 255, A: 255},
			Ground:    color.RGBA{R: 90, G: 105, B: 140, A: 255},
			Intensity: 1.15,
		},
		Lights: []nt3d.Light{
			{
				Kind:      nt3d.DirectionalLight,
				Direction: nt3dmath.Vec3{X: 0.4, Y: -1.0, Z: 0.6}.Normalize(),
				Color:     color.RGBA{R: 255, G: 250, B: 242, A: 255},
				Intensity: 0.85,
			},
		},
	}

	img, err := w.renderer.Render(frm)
	if err != nil {
		return nil, nil, err
	}
	b := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	return rgba, placements, nil
}

type wallDemo struct {
	eng        *wallEngine
	pic        *ntpicture.Picture
	shellTree  *ntlayout.ArenaTree
	shellRoot  ntlayout.NodeID
	topbarID   ntlayout.NodeID
	viewID     ntlayout.NodeID
	inspID     ntlayout.NodeID
	cols       int
	rows       int
	mode       surfaceMode
	yaw        float64
	pitch      float64
	placements []spatial.PanelPlacement
	quitting   bool
}

const wallShellJSON = `{
  "ntlayout": "1",
  "id": "wall-of-screens-shell",
  "root": {
    "display": "grid",
    "width": "100%",
    "height": "100%",
    "rows": "1row 1fr",
    "children": [
      { "id": "topbar", "slot": "topbar" },
      {
        "id": "body",
        "display": "flex",
        "children": [
          { "id": "viewport", "slot": "viewport", "flex-grow": 1 },
          {
            "id": "inspector",
            "slot": "inspector",
            "width": "36ch",
            "breakpoints": [
              { "when": { "max-width": "92ch" }, "display": "none" }
            ]
          }
        ]
      }
    ]
  }
}`

func newWallDemo(eng *wallEngine) (*wallDemo, error) {
	doc, err := spec.ParseJSON([]byte(wallShellJSON))
	if err != nil {
		return nil, err
	}
	tree, root, _, err := spec.BuildTree(doc)
	if err != nil {
		return nil, err
	}
	if err := term.ValidateAndScaleTree(tree, root, term.DefaultUnitPolicy()); err != nil {
		return nil, err
	}

	pic := ntpicture.New(ntpicture.Options{
		AutoMode: true,
		StableID: true,
		Render: ntpicture.Config{
			Transient:   true,
			Fit:         ntpicture.FitContain,
			Background:  color.NRGBA{R: 6, G: 10, B: 20, A: 255},
			KittyFormat: ntpicture.KittyFormatZlib,
		},
	})

	d := &wallDemo{
		eng:       eng,
		pic:       pic,
		shellTree: tree,
		shellRoot: root,
		cols:      112,
		rows:      30,
	}
	for i := range tree.Len() {
		id := ntlayout.NodeID(i)
		switch tree.Meta(id).ID {
		case "topbar":
			d.topbarID = id
		case "viewport":
			d.viewID = id
		case "inspector":
			d.inspID = id
		}
	}
	return d, nil
}

func (d *wallDemo) ContextID() string { return "ntlayout-wall-of-screens" }

func (d *wallDemo) Help() []key.Binding {
	return []key.Binding{
		demohelp.Key("Surface", "s"),
		demohelp.Key("Orbit L", "h"),
		demohelp.Key("Orbit R", "l"),
		demohelp.Key("Tilt Up", "k"),
		demohelp.Key("Tilt Dn", "j"),
		demohelp.Key("Reset", "r"),
		demohelp.Key("Quit", "q"),
	}
}

func (d *wallDemo) Summary() string {
	return fmt.Sprintf("Wall3D: surface=%s panels=%d yaw=%.2f",
		d.mode.String(), len(d.placements), d.yaw)
}

func (d *wallDemo) solveShell() (viewRect, inspRect term.CellRect) {
	_ = spec.EvaluateBreakpoints(d.shellTree, d.shellRoot, ntlayout.NewSize(float32(d.cols), float32(d.rows)), func(dim ntlayout.Dimension, _ bool) float32 {
		return dim.Value
	})
	solved := term.Solve(d.shellTree, d.shellRoot, d.cols, d.rows)
	v, _ := solved.ContentRect(d.viewID)
	in, _ := solved.ContentRect(d.inspID)
	return v, in
}

func (d *wallDemo) refreshScene() tea.Cmd {
	viewRect, _ := d.solveShell()
	vw := max(20, viewRect.Width)
	vh := max(8, viewRect.Height)
	sizeCmd := d.pic.SetSize(vw, vh)

	img, placements, err := d.eng.Render(d.mode, d.yaw, d.pitch, 640, 360, 150)
	if err != nil {
		return sizeCmd
	}
	d.placements = placements
	return tea.Batch(sizeCmd, d.pic.SetImageImmutable(img))
}

func (d *wallDemo) Init() tea.Cmd {
	return tea.Batch(d.pic.Init(), d.refreshScene())
}

func (d *wallDemo) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	picCmd := d.pic.Update(msg)

	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		if m.Width > 0 && m.Height > 0 {
			d.cols = m.Width
			d.rows = m.Height
		}
		return d, tea.Batch(picCmd, d.refreshScene())

	case tea.KeyPressMsg:
		switch m.String() {
		case "q", "ctrl+c", "esc":
			d.quitting = true
			return d, tea.Sequence(d.pic.Close(), tea.Quit)
		case "s":
			d.mode = (d.mode + 1) % 3
			return d, tea.Batch(picCmd, d.refreshScene())
		case "h", "left":
			d.yaw = max(-0.85, d.yaw-0.18)
			return d, tea.Batch(picCmd, d.refreshScene())
		case "l", "right":
			d.yaw = min(0.85, d.yaw+0.18)
			return d, tea.Batch(picCmd, d.refreshScene())
		case "k", "up":
			d.pitch = min(0.80, d.pitch+0.12)
			return d, tea.Batch(picCmd, d.refreshScene())
		case "j", "down":
			d.pitch = max(-0.45, d.pitch-0.12)
			return d, tea.Batch(picCmd, d.refreshScene())
		case "r":
			d.mode = surfaceCylinder
			d.yaw = 0
			d.pitch = 0
			return d, tea.Batch(picCmd, d.refreshScene())
		}
	}
	return d, picCmd
}

func (d *wallDemo) View() tea.View {
	if d.quitting {
		return tea.NewView("")
	}
	viewRect, inspRect := d.solveShell()

	pill := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#020617")).Background(lipgloss.Color("#38BDF8")).Padding(0, 1)
	barBg := lipgloss.NewStyle().Foreground(lipgloss.Color("#CBD5E1")).Background(lipgloss.Color("#0F172A"))
	status := fmt.Sprintf(" surface=%s │ [s] Surface  [h/l] Orbit  [j/k] Tilt  [r] Reset  [q] Quit", d.mode.String())
	topBar := pill.Render("NTLAYOUT 3D WALL") + barBg.Width(max(0, d.cols-18)).Render(ansi.Truncate(status, max(0, d.cols-18), ""))

	picView := d.pic.View()
	var body string
	if !inspRect.Empty() {
		insp := d.renderInspector(inspRect.Width, inspRect.Height)
		body = lipgloss.JoinHorizontal(lipgloss.Top, picView, insp)
	} else if !viewRect.Empty() {
		body = picView
	}

	v := tea.NewView(topBar + "\n" + body)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (d *wallDemo) renderInspector(w, h int) string {
	bold := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38BDF8"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))
	val := lipgloss.NewStyle().Foreground(lipgloss.Color("#E2E8F0"))

	lines := []string{
		bold.Render("SPATIAL PROJECTION"),
		muted.Render("Spec: dashboard.ntlayout.json"),
		val.Render(fmt.Sprintf("Surface: spatial.%s", strings.ToUpper(d.mode.String()[:1])+d.mode.String()[1:])),
		val.Render(fmt.Sprintf("Camera:  yaw=%+.2f pitch=%+.2f", d.yaw, d.pitch)),
		"",
		bold.Render("3D PANEL TRANSFORMS"),
	}
	for _, p := range d.placements {
		lines = append(lines,
			val.Render(fmt.Sprintf("• %-11s %.2fx%.2fm", p.Slot, p.SizeMeters.Width, p.SizeMeters.Height)),
			muted.Render(fmt.Sprintf("  pos=(%+.2f,%+.2f,%+.2f)", p.Position.X, p.Position.Y, p.Position.Z)),
		)
	}

	innerW := max(1, w-2)
	innerH := max(1, h-2)
	if len(lines) > innerH {
		lines = lines[:innerH]
	}
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], innerW, "")
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#334155")).
		Width(w).
		Height(h).
		Render(strings.Join(lines, "\n"))
}

func renderPanelTexture(ctx context.Context, eng *nttypeset.Engine, slot string, texSize image.Point) (*image.RGBA, error) {
	w := max(64, texSize.X)
	h := max(24, texSize.Y)

	tree := ntlayout.NewTree()
	rs := ntlayout.DefaultStyle()
	rs.Display = ntlayout.DisplayFlex
	rs.FlexDirection = ntlayout.FlexColumn
	rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	rs.Border = ntlayout.EdgesAll(ntlayout.Px(2))
	rs.Padding = ntlayout.EdgesAll(ntlayout.Px(8))
	root := tree.NewNode(rs)

	titleText := panelTitle(slot)
	doc := px.ParagraphDocument(titleText, 22, color.RGBA{R: 226, G: 242, B: 255, A: 255})
	ts := px.NewTypesetSlot(eng, doc)
	ts.Palette.Background = color.RGBA{R: 15, G: 23, B: 42, A: 255}

	hdrStyle := ntlayout.DefaultStyle()
	hdrStyle.FlexShrink = 0
	hdrNode := tree.NewLeaf(hdrStyle, ts.Measure())
	tree.AppendChild(root, hdrNode)

	bodyStyle := ntlayout.DefaultStyle()
	bodyStyle.FlexGrow = 1
	bodyNode := tree.NewNode(bodyStyle)
	tree.AppendChild(root, bodyNode)

	solved := px.Solve(tree, root, float32(w), float32(h), 1.0)
	return px.Render(ctx, solved, px.RenderOptions{
		Background: color.RGBA{R: 15, G: 23, B: 42, A: 255},
		BorderColors: map[ntlayout.NodeID]color.Color{
			root: color.RGBA{R: 56, G: 189, B: 248, A: 255},
		},
		TypesetSlots: map[ntlayout.NodeID]*px.TypesetSlot{
			hdrNode: ts,
		},
		Painters: map[ntlayout.NodeID]px.SlotPainter{
			bodyNode: func(dst *image.RGBA, contentPx, clipPx image.Rectangle) {
				paintSlotData(dst, slot, contentPx.Intersect(clipPx))
			},
		},
	})
}

func panelTitle(slot string) string {
	switch slot {
	case "header":
		return "NIMBLE MARKETS  •  BTC-USD 98,420.50 (+2.84%)"
	case "watchlist":
		return "WATCHLIST  •  BTC +2.8%  ETH +1.9%  SOL +5.4%"
	case "price-chart":
		return "BTC-USD PERPETUAL  •  1M CANDLES"
	case "orderbook":
		return "ORDER BOOK L2"
	case "depth":
		return "MARKET DEPTH"
	case "positions":
		return "POSITIONS  •  uPnL +$2,677.75"
	case "statusbar":
		return "WS CONNECTED (1.8ms)  •  CURVED CYLINDER WALL"
	default:
		return slot
	}
}

func paintSlotData(dst *image.RGBA, slot string, area image.Rectangle) {
	if area.Dx() < 8 || area.Dy() < 6 {
		return
	}
	green := color.RGBA{R: 74, G: 222, B: 128, A: 255}
	red := color.RGBA{R: 248, G: 113, B: 113, A: 255}
	cyan := color.RGBA{R: 56, G: 189, B: 248, A: 255}

	switch slot {
	case "price-chart":
		bars := max(8, area.Dx()/14)
		stepX := max(4, area.Dx()/bars)
		for i := range bars {
			x0 := area.Min.X + i*stepX + 2
			x1 := min(area.Max.X-1, x0+stepX-3)
			if x0 >= x1 {
				break
			}
			t := float64(i) * 0.42
			mid := 0.5 + 0.28*math.Sin(t)
			up := math.Cos(t*1.3) >= 0
			h := max(4, int(float64(area.Dy())*0.18))
			cy := area.Min.Y + int(float64(area.Dy())*(1.0-mid))
			y0 := max(area.Min.Y, cy-h/2)
			y1 := min(area.Max.Y, cy+h/2)
			c := green
			if !up {
				c = red
			}
			draw.Draw(dst, image.Rect(x0, y0, x1, y1), &image.Uniform{C: c}, image.Point{}, draw.Src)
		}
	case "depth":
		midX := area.Min.X + area.Dx()/2
		for x := area.Min.X; x < area.Max.X; x++ {
			var frac float64
			var col color.RGBA
			if x < midX {
				d := float64(midX-x) / float64(max(1, area.Dx()/2))
				frac = min(0.9, d*d*0.85+0.08)
				col = green
			} else {
				d := float64(x-midX) / float64(max(1, area.Dx()/2))
				frac = min(0.9, d*d*0.85+0.08)
				col = red
			}
			y0 := area.Max.Y - int(float64(area.Dy())*frac)
			draw.Draw(dst, image.Rect(x, y0, x+1, area.Max.Y), &image.Uniform{C: col}, image.Point{}, draw.Src)
		}
	default:
		rows := min(5, max(1, area.Dy()/12))
		rowH := max(3, area.Dy()/(rows*2+1))
		for r := range rows {
			y0 := area.Min.Y + r*rowH*2 + 2
			y1 := min(area.Max.Y, y0+rowH)
			w := int(float64(area.Dx()) * (0.35 + 0.12*float64((r*3+2)%5)))
			c := cyan
			if slot == "orderbook" && r < rows/2 {
				c = red
			} else if slot == "orderbook" {
				c = green
			}
			draw.Draw(dst, image.Rect(area.Min.X, y0, min(area.Max.X, area.Min.X+w), y1), &image.Uniform{C: c}, image.Point{}, draw.Src)
		}
	}
}

func buildUnitQuad(tex *nt3d.Texture) nt3d.Geometry {
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	n := nt3dmath.Vec3{X: 0, Y: 0, Z: 1}
	return nt3d.Geometry{
		Vertices: []nt3d.Vertex{
			{Position: nt3dmath.Vec3{X: -0.5, Y: -0.5, Z: 0}, Normal: n, Color: white},
			{Position: nt3dmath.Vec3{X: +0.5, Y: -0.5, Z: 0}, Normal: n, Color: white},
			{Position: nt3dmath.Vec3{X: +0.5, Y: +0.5, Z: 0}, Normal: n, Color: white},
			{Position: nt3dmath.Vec3{X: -0.5, Y: +0.5, Z: 0}, Normal: n, Color: white},
		},
		UV: []nt3d.UV{
			{U: 0, V: 1},
			{U: 1, V: 1},
			{U: 1, V: 0},
			{U: 0, V: 0},
		},
		Indices: []uint32{0, 1, 2, 0, 2, 3},
		Material: &nt3d.Material{
			Texture: tex,
			Phong: nt3d.PhongStyle{
				Specular:  0.2,
				Shininess: 24,
			},
		},
	}
}

func buildReferenceFloor(z float32) nt3d.Geometry {
	col := color.RGBA{R: 30, G: 41, B: 59, A: 255}
	var lines []nt3d.Vertex
	for i := -6; i <= 6; i++ {
		v := float32(i) * 0.6
		lines = append(lines,
			nt3d.Vertex{Position: nt3dmath.Vec3{X: -3.6, Y: v, Z: z}, Color: col},
			nt3d.Vertex{Position: nt3dmath.Vec3{X: +3.6, Y: v, Z: z}, Color: col},
			nt3d.Vertex{Position: nt3dmath.Vec3{X: v, Y: -3.6, Z: z}, Color: col},
			nt3d.Vertex{Position: nt3dmath.Vec3{X: v, Y: +3.6, Z: z}, Color: col},
		)
	}
	return nt3d.Geometry{Lines: lines, LineWidth: 1}
}

func main() {
	once := flag.Bool("once", false, "render a single headless 3D frame summary and exit")
	specPath := flag.String("spec", "", "optional path to dashboard.ntlayout.json (defaults to embedded canonical spec)")
	outPath := flag.String("out", "", "optional PNG output file path (implies -once)")
	width := flag.Int("width", 960, "rendered 3D frame width in pixels (headless mode)")
	height := flag.Int("height", 540, "rendered 3D frame height in pixels (headless mode)")
	flag.Parse()

	rawSpec := dashspec.DashboardJSON()
	specLabel := "embedded dashboard.ntlayout.json"
	if *specPath != "" {
		var err error
		rawSpec, err = os.ReadFile(*specPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "wall-of-screens: read %s: %v\n", *specPath, err)
			os.Exit(1)
		}
		specLabel = *specPath
	}

	if *once || *outPath != "" {
		eng, err := newWallEngine(context.Background(), rawSpec, 220)
		if err != nil {
			fmt.Fprintf(os.Stderr, "wall-of-screens: %v\n", err)
			os.Exit(1)
		}
		defer eng.Close()

		rgba, placements, err := eng.Render(surfaceCylinder, 0, 0, *width, *height, 220)
		if err != nil {
			fmt.Fprintf(os.Stderr, "wall-of-screens: %v\n", err)
			os.Exit(1)
		}
		if *outPath != "" {
			f, err := os.Create(*outPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "create %s: %v\n", *outPath, err)
				os.Exit(1)
			}
			encErr := png.Encode(f, rgba)
			closeErr := f.Close()
			if encErr != nil || closeErr != nil {
				fmt.Fprintf(os.Stderr, "write %s: %v %v\n", *outPath, encErr, closeErr)
				os.Exit(1)
			}
		}
		fmt.Printf("wall-of-screens: projected %d panels from %s into %dx%d RGBA frame\n",
			len(placements), specLabel, rgba.Bounds().Dx(), rgba.Bounds().Dy())
		for _, p := range placements {
			fmt.Printf("  %-12s pos=(%+.2f, %+.2f, %+.2f)m  size=(%.2fx%.2f)m  tex=%dx%dpx\n",
				p.Slot, p.Position.X, p.Position.Y, p.Position.Z,
				p.SizeMeters.Width, p.SizeMeters.Height, p.TexturePixels.X, p.TexturePixels.Y)
		}
		return
	}

	eng, err := newWallEngine(context.Background(), rawSpec, 150)
	if err != nil {
		fmt.Fprintf(os.Stderr, "wall-of-screens: %v\n", err)
		os.Exit(1)
	}
	defer eng.Close()

	demo, err := newWallDemo(eng)
	if err != nil {
		fmt.Fprintf(os.Stderr, "wall-of-screens: %v\n", err)
		os.Exit(1)
	}
	demohelp.Main(demo)
}
