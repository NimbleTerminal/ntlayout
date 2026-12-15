// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Package spatial projects solved 2D ntlayout rectangles onto 3D surfaces
// (planes, curved cylinders, and camera-facing billboards) as oriented quad
// transforms and recommended pixel texture sizes.
//
// Like the root ntlayout package, spatial has zero external dependencies so it
// can be imported freely in pure-Go and WebAssembly environments; its column-major
// [Mat4] and [Vec3] value types convert directly to nimbleterminal.dev/nt3d/math.
package spatial

import (
	"image"
	"math"

	"nimbleterminal.dev/ntlayout"
)

// Vec3 is a 3D float32 vector in right-handed world space.
type Vec3 struct {
	X, Y, Z float32
}

// Add returns v + o.
func (v Vec3) Add(o Vec3) Vec3 {
	return Vec3{X: v.X + o.X, Y: v.Y + o.Y, Z: v.Z + o.Z}
}

// Sub returns v - o.
func (v Vec3) Sub(o Vec3) Vec3 {
	return Vec3{X: v.X - o.X, Y: v.Y - o.Y, Z: v.Z - o.Z}
}

// Scale returns v * s.
func (v Vec3) Scale(s float32) Vec3 {
	return Vec3{X: v.X * s, Y: v.Y * s, Z: v.Z * s}
}

// Dot returns the dot product of v and o.
func (v Vec3) Dot(o Vec3) float32 {
	return v.X*o.X + v.Y*o.Y + v.Z*o.Z
}

// Cross returns the right-handed cross product v × o.
func (v Vec3) Cross(o Vec3) Vec3 {
	return Vec3{
		X: v.Y*o.Z - v.Z*o.Y,
		Y: v.Z*o.X - v.X*o.Z,
		Z: v.X*o.Y - v.Y*o.X,
	}
}

// Len returns the Euclidean length of v.
func (v Vec3) Len() float32 {
	dx, dy, dz := float64(v.X), float64(v.Y), float64(v.Z)
	return float32(math.Sqrt(dx*dx + dy*dy + dz*dz))
}

// Normalize returns a unit-length vector in the direction of v, or the zero
// vector if v has zero (or subnormal) length.
func (v Vec3) Normalize() Vec3 {
	dx, dy, dz := float64(v.X), float64(v.Y), float64(v.Z)
	l := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if l <= 1e-12 || math.IsNaN(l) || math.IsInf(l, 0) {
		return Vec3{}
	}
	return Vec3{
		X: float32(dx / l),
		Y: float32(dy / l),
		Z: float32(dz / l),
	}
}

// Mat4 is a column-major 4x4 affine transformation matrix matching
// nimbleterminal.dev/nt3d/math.Mat4 (`nt3dmath.Mat4(m)`).
type Mat4 [16]float32

// Identity returns the 4x4 identity matrix.
func Identity() Mat4 {
	return Mat4{
		1, 0, 0, 0,
		0, 1, 0, 0,
		0, 0, 1, 0,
		0, 0, 0, 1,
	}
}

// BasisTransform constructs a column-major affine matrix mapping a local XY
// unit quad ([-0.5, +0.5] x [-0.5, +0.5], +Z normal) into world space at pos
// with scaled basis axes (right*scaleX, up*scaleY, normal*scaleZ).
func BasisTransform(pos, right, up, normal Vec3, scaleX, scaleY, scaleZ float32) Mat4 {
	pos = sanitizeVec3(pos)
	right = sanitizeVec3(right)
	up = sanitizeVec3(up)
	normal = sanitizeVec3(normal)
	sx := clampFinite(scaleX, 1e-5, 1e12)
	sy := clampFinite(scaleY, 1e-5, 1e12)
	sz := clampFinite(scaleZ, 1e-5, 1e12)
	rx := right.Scale(sx)
	uy := up.Scale(sy)
	nz := normal.Scale(sz)
	return Mat4{
		rx.X, rx.Y, rx.Z, 0,
		uy.X, uy.Y, uy.Z, 0,
		nz.X, nz.Y, nz.Z, 0,
		pos.X, pos.Y, pos.Z, 1,
	}
}

// Point transforms a 3D point p by m (assuming affine row 3 = [0,0,0,1]).
func (m Mat4) Point(p Vec3) Vec3 {
	return Vec3{
		X: m[0]*p.X + m[4]*p.Y + m[8]*p.Z + m[12],
		Y: m[1]*p.X + m[5]*p.Y + m[9]*p.Z + m[13],
		Z: m[2]*p.X + m[6]*p.Y + m[10]*p.Z + m[14],
	}
}

// Direction transforms a 3D direction vector v by the upper-left 3x3 basis of m.
func (m Mat4) Direction(v Vec3) Vec3 {
	return Vec3{
		X: m[0]*v.X + m[4]*v.Y + m[8]*v.Z,
		Y: m[1]*v.X + m[5]*v.Y + m[9]*v.Z,
		Z: m[2]*v.X + m[6]*v.Y + m[10]*v.Z,
	}
}

// Determinant3 returns the determinant of the upper-left 3x3 linear basis.
// Positive values indicate an orientation-preserving (non-reflected) basis,
// as required by nt3d.Scene.SetTransform.
func (m Mat4) Determinant3() float64 {
	a00, a01, a02 := float64(m[0]), float64(m[4]), float64(m[8])
	a10, a11, a12 := float64(m[1]), float64(m[5]), float64(m[9])
	a20, a21, a22 := float64(m[2]), float64(m[6]), float64(m[10])
	return a00*(a11*a22-a12*a21) - a01*(a10*a22-a12*a20) + a02*(a10*a21-a11*a20)
}

// PanelPlacement describes a solved 2D layout rectangle projected onto a 3D surface.
type PanelPlacement struct {
	Node          ntlayout.NodeID
	Slot          string
	Rect2D        ntlayout.Rect
	Position      Vec3
	Right         Vec3
	Up            Vec3
	Normal        Vec3
	SizeMeters    ntlayout.Size[float32]
	Transform     Mat4
	TexturePixels image.Point
}

// Surface maps solved 2D rectangles inside a root 2D viewport onto 3D world space.
type Surface interface {
	Project(node ntlayout.NodeID, slot string, rect ntlayout.Rect, rootSize ntlayout.Size[float32]) PanelPlacement
}

// Plane maps a 2D layout onto a flat 3D rectangle centered at Center.
type Plane struct {
	Center         Vec3
	Right          Vec3    // +X tangent (defaults to {1, 0, 0})
	Up             Vec3    // +Y / top-of-layout tangent (defaults to {0, 0, 1})
	UnitsPerMeter  float32 // 2D layout units per meter (defaults to 100)
	PixelsPerMeter float32 // Recommended texture pixels per meter (defaults to 256)
}

// Project implements Surface.
func (p Plane) Project(node ntlayout.NodeID, slot string, rect ntlayout.Rect, rootSize ntlayout.Size[float32]) PanelPlacement {
	upm := defaultPositive(p.UnitsPerMeter, 100)
	ppm := defaultPositive(p.PixelsPerMeter, 256)
	center := sanitizeVec3(p.Center)

	right, up, normal := orthonormalFrame(
		sanitizeVec3(p.Right),
		sanitizeVec3(p.Up),
		Vec3{X: 1, Y: 0, Z: 0},
		Vec3{X: 0, Y: 0, Z: 1},
	)

	cx := rect.Origin.X + rect.Size.Width*0.5
	cy := rect.Origin.Y + rect.Size.Height*0.5
	dxMeters := (cx - rootSize.Width*0.5) / upm
	dyMeters := (rootSize.Height*0.5 - cy) / upm

	pos := center.Add(right.Scale(dxMeters)).Add(up.Scale(dyMeters))
	wMeters := max(rect.Size.Width, 0) / upm
	hMeters := max(rect.Size.Height, 0) / upm

	return buildPlacement(node, slot, rect, pos, right, up, normal, wMeters, hMeters, ppm)
}

// Cylinder wraps a 2D layout horizontally across a cylindrical arc centered at
// Center. When Concave is true (the typical curved control-room / wall-of-screens
// setup), panels face inward toward Center; when false, panels face outward.
type Cylinder struct {
	Center         Vec3
	Axis           Vec3    // Cylinder vertical up axis (defaults to {0, 0, 1})
	Forward        Vec3    // Horizontal direction from Center to arc midpoint (defaults to {0, 1, 0})
	Radius         float32 // Cylinder radius in meters (defaults to 2.5)
	ArcRadians     float32 // Total horizontal arc in radians (defaults to pi/2)
	UnitsPerMeter  float32 // 2D layout units per vertical meter (defaults to 100)
	PixelsPerMeter float32 // Recommended texture pixels per meter (defaults to 256)
	Concave        bool
}

// Project implements Surface.
func (c Cylinder) Project(node ntlayout.NodeID, slot string, rect ntlayout.Rect, rootSize ntlayout.Size[float32]) PanelPlacement {
	upm := defaultPositive(c.UnitsPerMeter, 100)
	ppm := defaultPositive(c.PixelsPerMeter, 256)
	radius := defaultPositive(c.Radius, 2.5)
	arc := min(defaultPositive(c.ArcRadians, math.Pi*0.5), float32(2*math.Pi))
	center := sanitizeVec3(c.Center)

	axisUp := sanitizeVec3(c.Axis).Normalize()
	if axisUp == (Vec3{}) {
		axisUp = Vec3{X: 0, Y: 0, Z: 1}
	}
	fwdNorm := sanitizeVec3(c.Forward).Normalize()
	// Viewer looking from Center along +fwd with head along +axisUp has right hand along fwd × axisUp.
	// Using cross-product magnitude avoids catastrophic cancellation when Forward is nearly parallel to Axis.
	rightZero := fwdNorm.Cross(axisUp)
	if rightZero.Len() <= 1e-4 {
		cand := Vec3{X: 0, Y: 1, Z: 0}
		if math.Abs(float64(axisUp.Dot(cand))) > 0.9 {
			cand = Vec3{X: 1, Y: 0, Z: 0}
		}
		rightZero = cand.Cross(axisUp)
	}
	rightZero = rightZero.Normalize()
	fwd := axisUp.Cross(rightZero).Normalize()

	var uNorm, spanFrac float32
	if rootSize.Width > 0 {
		uNorm = ((rect.Origin.X + rect.Size.Width*0.5) / rootSize.Width) - 0.5
		spanFrac = min(max(rect.Size.Width, 0)/rootSize.Width, 1)
	}
	theta := float64(uNorm * arc)
	sinT, cosT := float32(math.Sin(theta)), float32(math.Cos(theta))

	radial := fwd.Scale(cosT).Add(rightZero.Scale(sinT)).Normalize()
	tangent := fwd.Scale(-sinT).Add(rightZero.Scale(cosT)).Normalize()

	cy := rect.Origin.Y + rect.Size.Height*0.5
	dyMeters := (rootSize.Height*0.5 - cy) / upm
	pos := center.Add(radial.Scale(radius)).Add(axisUp.Scale(dyMeters))

	panelArc := min(float64(spanFrac*arc), math.Pi)
	// Chord width prevents adjacent flat panels on the cylinder from intersecting
	// while converging to arc length (radius * panelArc) for fine grids.
	wMeters := float32(2.0 * float64(radius) * math.Sin(panelArc*0.5))
	if wMeters < 0 {
		wMeters = -wMeters
	}
	hMeters := max(rect.Size.Height, 0) / upm

	var right Vec3
	if c.Concave {
		right = tangent
	} else {
		right = tangent.Scale(-1)
	}
	// Derive normal = right × axisUp to guarantee exact right-handedness
	// (inward -radial when Concave, outward +radial otherwise).
	normal := right.Cross(axisUp).Normalize()

	return buildPlacement(node, slot, rect, pos, right, axisUp, normal, wMeters, hMeters, ppm)
}

// Billboard maps a 2D layout onto a flat plane centered at Origin whose normal
// always faces CameraPos.
type Billboard struct {
	Origin         Vec3
	CameraPos      Vec3
	Up             Vec3    // World up reference (defaults to {0, 0, 1})
	UnitsPerMeter  float32 // 2D layout units per meter (defaults to 100)
	PixelsPerMeter float32 // Recommended texture pixels per meter (defaults to 256)
}

// Project implements Surface.
func (b Billboard) Project(node ntlayout.NodeID, slot string, rect ntlayout.Rect, rootSize ntlayout.Size[float32]) PanelPlacement {
	upm := defaultPositive(b.UnitsPerMeter, 100)
	ppm := defaultPositive(b.PixelsPerMeter, 256)
	origin := sanitizeVec3(b.Origin)
	camPos := sanitizeVec3(b.CameraPos)

	worldUp := sanitizeVec3(b.Up).Normalize()
	if worldUp == (Vec3{}) {
		worldUp = Vec3{X: 0, Y: 0, Z: 1}
	}

	normal := camPos.Sub(origin).Normalize()
	if normal == (Vec3{}) {
		normal = Vec3{X: 0, Y: -1, Z: 0}
	}
	if math.Abs(float64(normal.Dot(worldUp))) > 0.999 {
		worldUp = Vec3{X: 0, Y: 1, Z: 0}
		if math.Abs(float64(normal.Dot(worldUp))) > 0.999 {
			worldUp = Vec3{X: 1, Y: 0, Z: 0}
		}
	}

	// Viewer looking along -normal has right = worldUp × normal.
	right := worldUp.Cross(normal).Normalize()
	up := normal.Cross(right).Normalize()
	normal = right.Cross(up).Normalize()

	cx := rect.Origin.X + rect.Size.Width*0.5
	cy := rect.Origin.Y + rect.Size.Height*0.5
	dxMeters := (cx - rootSize.Width*0.5) / upm
	dyMeters := (rootSize.Height*0.5 - cy) / upm

	pos := origin.Add(right.Scale(dxMeters)).Add(up.Scale(dyMeters))
	wMeters := max(rect.Size.Width, 0) / upm
	hMeters := max(rect.Size.Height, 0) / upm

	return buildPlacement(node, slot, rect, pos, right, up, normal, wMeters, hMeters, ppm)
}

// ProjectNodes walks a solved layout tree from root in deterministic pre-order,
// computing absolute 2D coordinates and projecting every visible node accepted
// by filter onto surface.
func ProjectNodes(
	tree ntlayout.Tree,
	root ntlayout.NodeID,
	surface Surface,
	filter func(ntlayout.NodeID) (slot string, include bool),
) []PanelPlacement {
	if tree == nil || root == ntlayout.NoNode || surface == nil {
		return nil
	}
	rootLayout := tree.NodeState(root).Final
	rootSize := rootLayout.Size

	var out []PanelPlacement
	var walk func(id ntlayout.NodeID, parentX, parentY float32)
	walk = func(id ntlayout.NodeID, parentX, parentY float32) {
		if tree.Style(id).Display == ntlayout.DisplayNone {
			return
		}
		lay := tree.NodeState(id).Final
		absX := parentX + lay.Location.X
		absY := parentY + lay.Location.Y
		rect := ntlayout.Rect{
			Origin: ntlayout.Point{X: absX, Y: absY},
			Size:   lay.Size,
		}
		if filter != nil {
			if slot, ok := filter(id); ok && rect.Size.Width > 0 && rect.Size.Height > 0 {
				out = append(out, surface.Project(id, slot, rect, rootSize))
			}
		} else if len(tree.Children(id)) == 0 && rect.Size.Width > 0 && rect.Size.Height > 0 {
			out = append(out, surface.Project(id, "", rect, rootSize))
		}
		for _, ch := range tree.Children(id) {
			walk(ch, absX, absY)
		}
	}
	walk(root, -rootLayout.Location.X, -rootLayout.Location.Y)
	return out
}

// ProjectSlots projects all visible nodes present in nodeToSlot (or all leaves
// when nodeToSlot is nil) onto surface in deterministic tree order.
func ProjectSlots(
	tree ntlayout.Tree,
	root ntlayout.NodeID,
	surface Surface,
	nodeToSlot map[ntlayout.NodeID]string,
) []PanelPlacement {
	if nodeToSlot == nil {
		return ProjectNodes(tree, root, surface, nil)
	}
	return ProjectNodes(tree, root, surface, func(id ntlayout.NodeID) (string, bool) {
		s, ok := nodeToSlot[id]
		return s, ok
	})
}

func buildPlacement(
	node ntlayout.NodeID,
	slot string,
	rect ntlayout.Rect,
	pos, right, up, normal Vec3,
	wMeters, hMeters, ppm float32,
) PanelPlacement {
	const maxTexPixels = 1 << 30 // fits signed 32-bit int on wasm32
	pos = sanitizeVec3(pos)
	wMeters = clampFinite(wMeters, 0, 1e12)
	hMeters = clampFinite(hMeters, 0, 1e12)
	ppm = clampFinite(ppm, 1e-5, 1e9)
	texW := clampPixelDim(math.Round(float64(wMeters)*float64(ppm)), maxTexPixels)
	texH := clampPixelDim(math.Round(float64(hMeters)*float64(ppm)), maxTexPixels)
	if (wMeters > 0 || rect.Size.Width > 0) && texW < 1 {
		texW = 1
	}
	if (hMeters > 0 || rect.Size.Height > 0) && texH < 1 {
		texH = 1
	}
	return PanelPlacement{
		Node:          node,
		Slot:          slot,
		Rect2D:        rect,
		Position:      pos,
		Right:         right,
		Up:            up,
		Normal:        normal,
		SizeMeters:    ntlayout.NewSize(wMeters, hMeters),
		Transform:     BasisTransform(pos, right, up, normal, wMeters, hMeters, 1),
		TexturePixels: image.Point{X: texW, Y: texH},
	}
}

func orthonormalFrame(right, up, defRight, defUp Vec3) (Vec3, Vec3, Vec3) {
	r := right.Normalize()
	if r == (Vec3{}) {
		r = defRight
	}
	upNorm := up.Normalize()
	n := r.Cross(upNorm)
	if n.Len() <= 1e-4 {
		n = r.Cross(defUp)
		if n.Len() <= 1e-4 {
			n = r.Cross(Vec3{X: 0, Y: 1, Z: 0})
			if n.Len() <= 1e-4 {
				n = r.Cross(Vec3{X: 1, Y: 0, Z: 0})
			}
		}
	}
	n = n.Normalize()
	u := n.Cross(r).Normalize()
	n = r.Cross(u).Normalize()
	return r, u, n
}

func sanitizeVec3(v Vec3) Vec3 {
	if math.IsNaN(float64(v.X)) || math.IsInf(float64(v.X), 0) ||
		math.IsNaN(float64(v.Y)) || math.IsInf(float64(v.Y), 0) ||
		math.IsNaN(float64(v.Z)) || math.IsInf(float64(v.Z), 0) {
		return Vec3{}
	}
	return v
}

func defaultPositive(v, fallback float32) float32 {
	if v > 0 && !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) {
		return v
	}
	return fallback
}

func clampFinite(v, lo, hi float32) float32 {
	if math.IsNaN(float64(v)) || v < lo {
		return lo
	}
	if math.IsInf(float64(v), 1) || v > hi {
		return hi
	}
	return v
}

func clampPixelDim(v float64, hi int) int {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	if v >= float64(hi) {
		return hi
	}
	return int(v)
}
