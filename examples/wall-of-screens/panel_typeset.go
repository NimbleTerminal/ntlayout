// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

//go:build !(tinygo && js)

package main

import (
	"context"
	"fmt"
	"image"
	"image/color"

	"nimbleterminal.dev/nt3d"
	"nimbleterminal.dev/nttypeset"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/px"
	"nimbleterminal.dev/ntlayout/spatial"
)

func scaleSpecTreeUnits(tree *ntlayout.ArenaTree, root ntlayout.NodeID) error {
	return px.ValidateAndScaleTree(tree, root, px.UnitPolicy{PxPerCh: 10, PxPerRow: 20})
}

func buildPanelTextures(ctx context.Context, placements []spatial.PanelPlacement) (map[string]*nt3d.Texture, error) {
	eng, err := px.NewDefaultEngine()
	if err != nil {
		return nil, fmt.Errorf("nttypeset engine: %w", err)
	}
	textures := make(map[string]*nt3d.Texture, len(placements))
	for _, pl := range placements {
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
	return textures, nil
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
