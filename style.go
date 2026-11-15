// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package ntlayout

import "fmt"

// Option represents an optional value of type T without pointer allocation.
type Option[T any] struct {
	value T
	valid bool
}

// Some constructs a populated Option[T].
func Some[T any](v T) Option[T] { return Option[T]{value: v, valid: true} }

// None constructs an empty Option[T].
func None[T any]() Option[T] { return Option[T]{} }

// IsSome reports whether o holds a value.
func (o Option[T]) IsSome() bool { return o.valid }

// IsNone reports whether o is empty.
func (o Option[T]) IsNone() bool { return !o.valid }

// Unwrap returns the contained value and whether it was present.
func (o Option[T]) Unwrap() (T, bool) { return o.value, o.valid }

// UnwrapOr returns the contained value when present, or def otherwise.
func (o Option[T]) UnwrapOr(def T) T {
	if o.valid {
		return o.value
	}
	return def
}

// Size holds a 2D width and height pair of type T.
type Size[T any] struct {
	Width  T
	Height T
}

// NewSize constructs a Size[T].
func NewSize[T any](width, height T) Size[T] {
	return Size[T]{Width: width, Height: height}
}

// Point is a 2D coordinate in abstract float32 layout units.
type Point struct {
	X float32
	Y float32
}

// Add returns p + q.
func (p Point) Add(q Point) Point { return Point{X: p.X + q.X, Y: p.Y + q.Y} }

// Sub returns p - q.
func (p Point) Sub(q Point) Point { return Point{X: p.X - q.X, Y: p.Y - q.Y} }

// Rect is an axis-aligned rectangle in abstract float32 layout units.
type Rect struct {
	Origin Point
	Size   Size[float32]
}

// Right returns the X coordinate of r's right edge.
func (r Rect) Right() float32 { return r.Origin.X + r.Size.Width }

// Bottom returns the Y coordinate of r's bottom edge.
func (r Rect) Bottom() float32 { return r.Origin.Y + r.Size.Height }

// Contains reports whether p lies within [Origin, Origin+Size) (half-open, or
// inclusive at zero size when matching exact point queries is handled by callers).
func (r Rect) Contains(p Point) bool {
	return p.X >= r.Origin.X && p.X < r.Right() && p.Y >= r.Origin.Y && p.Y < r.Bottom()
}

// Edges holds resolved float32 thicknesses for the four sides of a box.
type Edges struct {
	Top    float32
	Right  float32
	Bottom float32
	Left   float32
}

// Horizontal returns Left + Right.
func (e Edges) Horizontal() float32 { return e.Left + e.Right }

// Vertical returns Top + Bottom.
func (e Edges) Vertical() float32 { return e.Top + e.Bottom }

// Axes returns Size{Width: Horizontal(), Height: Vertical()}.
func (e Edges) Axes() Size[float32] {
	return Size[float32]{Width: e.Horizontal(), Height: e.Vertical()}
}

// EdgeDims holds style dimensions for the four sides of a box (padding, border,
// margin, or inset).
type EdgeDims struct {
	Top    Dimension
	Right  Dimension
	Bottom Dimension
	Left   Dimension
}

// EdgesAll sets all four edges to d.
func EdgesAll(d Dimension) EdgeDims {
	return EdgeDims{Top: d, Right: d, Bottom: d, Left: d}
}

// EdgesSymmetric sets Top/Bottom to vertical and Left/Right to horizontal.
func EdgesSymmetric(vertical, horizontal Dimension) EdgeDims {
	return EdgeDims{Top: vertical, Right: horizontal, Bottom: vertical, Left: horizontal}
}

// Unit is an optional unit hint carried by a [Dimension] or [TrackBreadth].
// The core solver treats all resolved lengths as abstract float32 units;
// backends validate or scale unit hints at load/bind time.
type Unit uint8

const (
	UnitNone Unit = iota // unitless abstract number
	UnitCh               // "ch"  — terminal horizontal cell hint
	UnitRow              // "row" — terminal vertical row hint
	UnitPx               // "px"  — pixel hint
	UnitM                // "m"   — meter hint (3D spatial surfaces)
)

// String returns the canonical unit suffix ("" for UnitNone).
func (u Unit) String() string {
	switch u {
	case UnitNone:
		return ""
	case UnitCh:
		return "ch"
	case UnitRow:
		return "row"
	case UnitPx:
		return "px"
	case UnitM:
		return "m"
	default:
		return fmt.Sprintf("unit(%d)", uint8(u))
	}
}

// ParseUnit parses a recognized unit suffix. Unknown suffixes return false.
func ParseUnit(suffix string) (Unit, bool) {
	switch suffix {
	case "":
		return UnitNone, true
	case "ch":
		return UnitCh, true
	case "row":
		return UnitRow, true
	case "px":
		return UnitPx, true
	case "m":
		return UnitM, true
	default:
		return UnitNone, false
	}
}

// DimKind identifies how a [Dimension] is resolved.
type DimKind uint8

const (
	DimAuto    DimKind = iota // "auto" (zero value)
	DimLength                 // fixed scalar length in abstract units (+ optional Unit hint)
	DimPercent                // percentage in [0..100] scale (e.g. 50 means 50%)
	DimNone                   // "none" (unconstrained max-width / max-height)
	DimContent                // "content" (valid on FlexBasis per CSS Flexbox §9.2)
)

// Dimension is a CSS box sizing value. Its 8-byte layout packs Value, Kind, and
// Unit with zero heap allocation.
type Dimension struct {
	Value float32
	Kind  DimKind
	Unit  Unit
}

// Auto returns an "auto" Dimension.
func Auto() Dimension { return Dimension{Kind: DimAuto} }

// Zero returns a unitless zero-length Dimension.
func Zero() Dimension { return Dimension{Kind: DimLength, Value: 0} }

// Length returns a unitless fixed-length Dimension of n abstract units.
func Length(n float32) Dimension { return Dimension{Kind: DimLength, Value: n} }

// LengthUnit returns a fixed-length Dimension carrying an explicit unit hint.
func LengthUnit(n float32, u Unit) Dimension {
	return Dimension{Kind: DimLength, Value: n, Unit: u}
}

// Ch returns a fixed-length Dimension with the "ch" terminal column hint.
func Ch(n float32) Dimension { return LengthUnit(n, UnitCh) }

// Row returns a fixed-length Dimension with the "row" terminal line hint.
func Row(n float32) Dimension { return LengthUnit(n, UnitRow) }

// Px returns a fixed-length Dimension with the "px" pixel hint.
func Px(n float32) Dimension { return LengthUnit(n, UnitPx) }

// Meters returns a fixed-length Dimension with the "m" spatial meter hint.
func Meters(n float32) Dimension { return LengthUnit(n, UnitM) }

// Percent returns a percentage Dimension where p is in percentage points
// (e.g. Percent(50) represents "50%", resolved as 0.50 * basis).
func Percent(p float32) Dimension { return Dimension{Kind: DimPercent, Value: p} }

// MaxNone returns an unconstrained "none" Dimension for MaxSize.
func MaxNone() Dimension { return Dimension{Kind: DimNone} }

// BasisContent returns a "content" Dimension for Style.FlexBasis.
func BasisContent() Dimension { return Dimension{Kind: DimContent} }

// IsAuto reports whether d is automatic (or "none" when used on MaxSize).
func (d Dimension) IsAuto() bool { return d.Kind == DimAuto }

// IsDefinite reports whether d can resolve against a definite basis (or without
// a basis for DimLength).
func (d Dimension) IsDefinite(basis Option[float32]) bool {
	switch d.Kind {
	case DimLength:
		return true
	case DimPercent:
		return basis.IsSome()
	default:
		return false
	}
}

// Resolve resolves d against an optional percentage basis.
func (d Dimension) Resolve(basis Option[float32]) Option[float32] {
	switch d.Kind {
	case DimLength:
		return Some(d.Value)
	case DimPercent:
		if b, ok := basis.Unwrap(); ok {
			return Some(b * d.Value * 0.01)
		}
		return None[float32]()
	default:
		return None[float32]()
	}
}

// Display controls which layout formatting context a node establishes.
type Display uint8

const (
	DisplayBlock      Display = iota // vertical block stack (default)
	DisplayFlex                      // CSS Flexbox Level 1
	DisplayGrid                      // CSS Grid Level 1
	DisplayNone                      // excluded from layout (zero geometry)
	DisplayVolumetric                // reserved for future 3D volumetric packing (not implemented in v1 2D solver)
)

func (d Display) String() string {
	switch d {
	case DisplayBlock:
		return "block"
	case DisplayFlex:
		return "flex"
	case DisplayGrid:
		return "grid"
	case DisplayNone:
		return "none"
	case DisplayVolumetric:
		return "volumetric"
	default:
		return fmt.Sprintf("display(%d)", uint8(d))
	}
}

// Direction specifies inline progression direction. v1 solves LTR while keeping
// logical alignment APIs direction-aware so RTL can be added cleanly later.
type Direction uint8

const (
	DirectionInherit Direction = iota
	DirectionLTR
	DirectionRTL
)

func (d Direction) String() string {
	switch d {
	case DirectionInherit:
		return "inherit"
	case DirectionLTR:
		return "ltr"
	case DirectionRTL:
		return "rtl"
	default:
		return fmt.Sprintf("direction(%d)", uint8(d))
	}
}

// BoxSizing determines whether Size, MinSize, MaxSize, and FlexBasis measure
// the border box or content box. BorderBox is the default in ntlayout (see DECISIONS.md D3).
type BoxSizing uint8

const (
	BoxSizingBorderBox  BoxSizing = iota // default
	BoxSizingContentBox                  // CSS initial value, opt-in in ntlayout
)

func (b BoxSizing) String() string {
	switch b {
	case BoxSizingBorderBox:
		return "border-box"
	case BoxSizingContentBox:
		return "content-box"
	default:
		return fmt.Sprintf("box-sizing(%d)", uint8(b))
	}
}

// Position controls normal-flow vs. out-of-flow containing-block placement.
type Position uint8

const (
	PositionRelative Position = iota
	PositionAbsolute
)

func (p Position) String() string {
	switch p {
	case PositionRelative:
		return "relative"
	case PositionAbsolute:
		return "absolute"
	default:
		return fmt.Sprintf("position(%d)", uint8(p))
	}
}

// Overflow controls clipping, scrollbars, and automatic minimum size clamping.
type Overflow uint8

const (
	OverflowVisible Overflow = iota
	OverflowClip
	OverflowScroll
)

func (o Overflow) String() string {
	switch o {
	case OverflowVisible:
		return "visible"
	case OverflowClip:
		return "clip"
	case OverflowScroll:
		return "scroll"
	default:
		return fmt.Sprintf("overflow(%d)", uint8(o))
	}
}

// AllowsAutoMin reports whether this overflow mode preserves CSS content-based
// automatic minimum size (true only for OverflowVisible per CSS Flexbox §4.5 / Grid §6.6).
func (o Overflow) AllowsAutoMin() bool { return o == OverflowVisible }

// FlexDirection sets a Flex container's main axis and progression sign.
type FlexDirection uint8

const (
	FlexRow FlexDirection = iota
	FlexColumn
	FlexRowReverse
	FlexColumnReverse
)

// IsRow reports whether the main axis is horizontal.
func (d FlexDirection) IsRow() bool { return d == FlexRow || d == FlexRowReverse }

// IsColumn reports whether the main axis is vertical.
func (d FlexDirection) IsColumn() bool { return d == FlexColumn || d == FlexColumnReverse }

// IsReverse reports whether items progress in reverse along the main axis.
func (d FlexDirection) IsReverse() bool { return d == FlexRowReverse || d == FlexColumnReverse }

func (d FlexDirection) String() string {
	switch d {
	case FlexRow:
		return "row"
	case FlexColumn:
		return "column"
	case FlexRowReverse:
		return "row-reverse"
	case FlexColumnReverse:
		return "column-reverse"
	default:
		return fmt.Sprintf("flex-direction(%d)", uint8(d))
	}
}

// FlexWrap controls line wrapping in a Flex container.
type FlexWrap uint8

const (
	FlexNoWrap FlexWrap = iota
	FlexWrapWrap
	FlexWrapReverse
)

func (w FlexWrap) String() string {
	switch w {
	case FlexNoWrap:
		return "nowrap"
	case FlexWrapWrap:
		return "wrap"
	case FlexWrapReverse:
		return "wrap-reverse"
	default:
		return fmt.Sprintf("flex-wrap(%d)", uint8(w))
	}
}

// ContentAlignment aligns tracks or flex lines within a container
// (JustifyContent and AlignContent).
type ContentAlignment uint8

const (
	AlignContentNormal ContentAlignment = iota
	AlignContentStart
	AlignContentEnd
	AlignContentFlexStart
	AlignContentFlexEnd
	AlignContentCenter
	AlignContentStretch
	AlignContentSpaceBetween
	AlignContentSpaceAround
	AlignContentSpaceEvenly
)

func (a ContentAlignment) String() string {
	switch a {
	case AlignContentNormal:
		return "normal"
	case AlignContentStart:
		return "start"
	case AlignContentEnd:
		return "end"
	case AlignContentFlexStart:
		return "flex-start"
	case AlignContentFlexEnd:
		return "flex-end"
	case AlignContentCenter:
		return "center"
	case AlignContentStretch:
		return "stretch"
	case AlignContentSpaceBetween:
		return "space-between"
	case AlignContentSpaceAround:
		return "space-around"
	case AlignContentSpaceEvenly:
		return "space-evenly"
	default:
		return fmt.Sprintf("content-alignment(%d)", uint8(a))
	}
}

// ItemAlignment aligns individual items within their grid area or flex line
// (JustifyItems, AlignItems, JustifySelf, AlignSelf).
type ItemAlignment uint8

const (
	AlignItemAuto ItemAlignment = iota
	AlignItemStart
	AlignItemEnd
	AlignItemFlexStart
	AlignItemFlexEnd
	AlignItemCenter
	AlignItemStretch
	AlignItemBaseline
)

func (a ItemAlignment) String() string {
	switch a {
	case AlignItemAuto:
		return "auto"
	case AlignItemStart:
		return "start"
	case AlignItemEnd:
		return "end"
	case AlignItemFlexStart:
		return "flex-start"
	case AlignItemFlexEnd:
		return "flex-end"
	case AlignItemCenter:
		return "center"
	case AlignItemStretch:
		return "stretch"
	case AlignItemBaseline:
		return "baseline"
	default:
		return fmt.Sprintf("item-alignment(%d)", uint8(a))
	}
}

// TrackBreadthKind identifies a CSS Grid track breadth primitive.
type TrackBreadthKind uint8

const (
	BreadthAuto TrackBreadthKind = iota
	BreadthLength
	BreadthPercent
	BreadthFr
	BreadthMinContent
	BreadthMaxContent
	BreadthFitContent
)

// TrackBreadth is one bound (min or max) of a CSS Grid track sizing function.
type TrackBreadth struct {
	Value float32
	Kind  TrackBreadthKind
	Unit  Unit
}

// BreadthAutoVal returns an "auto" track breadth.
func BreadthAutoVal() TrackBreadth { return TrackBreadth{Kind: BreadthAuto} }

// BreadthLengthVal returns a fixed-length track breadth.
func BreadthLengthVal(n float32, u Unit) TrackBreadth {
	return TrackBreadth{Kind: BreadthLength, Value: n, Unit: u}
}

// BreadthPercentVal returns a percentage track breadth (e.g. 25 for "25%").
func BreadthPercentVal(p float32) TrackBreadth {
	return TrackBreadth{Kind: BreadthPercent, Value: p}
}

// Fr returns a flexible "<n>fr" track breadth.
func Fr(n float32) TrackBreadth { return TrackBreadth{Kind: BreadthFr, Value: n} }

// MinContent returns a "min-content" track breadth.
func MinContent() TrackBreadth { return TrackBreadth{Kind: BreadthMinContent} }

// MaxContent returns a "max-content" track breadth.
func MaxContent() TrackBreadth { return TrackBreadth{Kind: BreadthMaxContent} }

// FitContent returns a "fit-content(limit)" max track breadth.
func FitContent(limit Dimension) TrackBreadth {
	switch limit.Kind {
	case DimPercent:
		return TrackBreadth{Kind: BreadthFitContent, Value: -limit.Value, Unit: UnitNone}
	default:
		// Non-negative Value encodes length with Unit; negative encodes percentage
		// only internally if needed, though TrackSize stores explicit FitContent Dim.
		return TrackBreadth{Kind: BreadthFitContent, Value: limit.Value, Unit: limit.Unit}
	}
}

// IsIntrinsic reports whether b depends on item content measurements.
func (b TrackBreadth) IsIntrinsic() bool {
	return b.Kind == BreadthAuto || b.Kind == BreadthMinContent || b.Kind == BreadthMaxContent || b.Kind == BreadthFitContent
}

// IsFlexible reports whether b is an "<n>fr" flexible breadth.
func (b TrackBreadth) IsFlexible() bool { return b.Kind == BreadthFr }

// TrackSyntax records how a [TrackSize] was written so specs round-trip
// losslessly (e.g. "1fr" stays "1fr" rather than expanding to "minmax(auto, 1fr)").
type TrackSyntax uint8

const (
	TrackSyntaxSingle TrackSyntax = iota
	TrackSyntaxMinMax
	TrackSyntaxFitContent
)

// TrackSize defines a single non-repeating CSS Grid track sizing function.
type TrackSize struct {
	Min    TrackBreadth
	Max    TrackBreadth
	Limit  Dimension // populated when Syntax == TrackSyntaxFitContent
	Syntax TrackSyntax
}

// TrackAuto constructs an "auto" track.
func TrackAuto() TrackSize {
	b := BreadthAutoVal()
	return TrackSize{Min: b, Max: b, Syntax: TrackSyntaxSingle}
}

// TrackDim constructs a fixed length or percentage track from d.
func TrackDim(d Dimension) TrackSize {
	switch d.Kind {
	case DimLength:
		b := BreadthLengthVal(d.Value, d.Unit)
		return TrackSize{Min: b, Max: b, Syntax: TrackSyntaxSingle}
	case DimPercent:
		b := BreadthPercentVal(d.Value)
		return TrackSize{Min: b, Max: b, Syntax: TrackSyntaxSingle}
	default:
		return TrackAuto()
	}
}

// TrackLength constructs a unitless fixed-length track.
func TrackLength(n float32) TrackSize { return TrackDim(Length(n)) }

// TrackCh constructs a "ch"-hinted fixed-length track.
func TrackCh(n float32) TrackSize { return TrackDim(Ch(n)) }

// TrackRow constructs a "row"-hinted fixed-length track.
func TrackRow(n float32) TrackSize { return TrackDim(Row(n)) }

// TrackPx constructs a "px"-hinted fixed-length track.
func TrackPx(n float32) TrackSize { return TrackDim(Px(n)) }

// TrackPercent constructs a "<p>%" percentage track.
func TrackPercent(p float32) TrackSize { return TrackDim(Percent(p)) }

// TrackFr constructs an "<n>fr" flexible track. Per CSS Grid §7.2.3, a standalone
// <flex> value implies an "auto" minimum sizing function.
func TrackFr(n float32) TrackSize {
	return TrackSize{
		Min:    BreadthAutoVal(),
		Max:    Fr(n),
		Syntax: TrackSyntaxSingle,
	}
}

// TrackMinContent constructs a "min-content" track.
func TrackMinContent() TrackSize {
	b := MinContent()
	return TrackSize{Min: b, Max: b, Syntax: TrackSyntaxSingle}
}

// TrackMaxContent constructs a "max-content" track.
func TrackMaxContent() TrackSize {
	b := MaxContent()
	return TrackSize{Min: b, Max: b, Syntax: TrackSyntaxSingle}
}

// TrackFitContent constructs a "fit-content(limit)" track.
func TrackFitContent(limit Dimension) TrackSize {
	return TrackSize{
		Min:    BreadthAutoVal(),
		Max:    TrackBreadth{Kind: BreadthFitContent, Value: limit.Value, Unit: limit.Unit},
		Limit:  limit,
		Syntax: TrackSyntaxFitContent,
	}
}

// TrackMinMax constructs a "minmax(min, max)" track.
func TrackMinMax(minBreadth, maxBreadth TrackBreadth) TrackSize {
	return TrackSize{
		Min:    minBreadth,
		Max:    maxBreadth,
		Syntax: TrackSyntaxMinMax,
	}
}

// RepeatMode specifies whether a [TrackDef] is a single track or a repeat() clause.
type RepeatMode uint8

const (
	RepeatNone     RepeatMode = iota // single TrackSize
	RepeatCount                      // repeat(Count, Tracks...)
	RepeatAutoFill                   // repeat(auto-fill, Tracks...)
	RepeatAutoFit                    // repeat(auto-fit, Tracks...)
)

// TrackDef is one entry in a GridTemplateColumns or GridTemplateRows list:
// either a single track or a repeat(...) notation, optionally backed by a "$var"
// reference for lossless spec round-tripping.
type TrackDef struct {
	Single         TrackSize
	Tracks         []TrackSize
	InnerLineNames [][]string // len == len(Tracks)+1 when line names appear inside repeat()
	Var            string     // optional "$name" variable origin
	Count          uint16
	Repeat         RepeatMode
}

// SingleTrack wraps a TrackSize as a TrackDef.
func SingleTrack(t TrackSize) TrackDef { return TrackDef{Single: t, Repeat: RepeatNone} }

// Repeat constructs a repeat(count, tracks...) TrackDef.
func Repeat(count uint16, tracks ...TrackSize) TrackDef {
	return TrackDef{
		Repeat: RepeatCount,
		Count:  count,
		Tracks: append([]TrackSize(nil), tracks...),
	}
}

// RepeatAutoFillTracks constructs a repeat(auto-fill, tracks...) TrackDef.
func RepeatAutoFillTracks(tracks ...TrackSize) TrackDef {
	return TrackDef{
		Repeat: RepeatAutoFill,
		Tracks: append([]TrackSize(nil), tracks...),
	}
}

// RepeatAutoFitTracks constructs a repeat(auto-fit, tracks...) TrackDef.
func RepeatAutoFitTracks(tracks ...TrackSize) TrackDef {
	return TrackDef{
		Repeat: RepeatAutoFit,
		Tracks: append([]TrackSize(nil), tracks...),
	}
}

// GridTemplate defines an explicit column or row track list and optional
// bracketed [line-name] sets between tracks (len(LineNames) == len(Tracks)+1
// when populated).
type GridTemplate struct {
	Tracks    []TrackDef
	LineNames [][]string
}

// NewGridTemplate constructs a GridTemplate from simple single tracks.
func NewGridTemplate(tracks ...TrackSize) GridTemplate {
	defs := make([]TrackDef, len(tracks))
	for i, t := range tracks {
		defs[i] = SingleTrack(t)
	}
	return GridTemplate{Tracks: defs}
}

// GridAutoFlow controls automatic placement order and sparse vs. dense packing.
type GridAutoFlow uint8

const (
	AutoFlowRow GridAutoFlow = iota
	AutoFlowColumn
	AutoFlowRowDense
	AutoFlowColumnDense
)

// IsColumn reports whether auto-placement advances by column.
func (f GridAutoFlow) IsColumn() bool {
	return f == AutoFlowColumn || f == AutoFlowColumnDense
}

// IsDense reports whether dense backtracking is enabled.
func (f GridAutoFlow) IsDense() bool {
	return f == AutoFlowRowDense || f == AutoFlowColumnDense
}

func (f GridAutoFlow) String() string {
	switch f {
	case AutoFlowRow:
		return "row"
	case AutoFlowColumn:
		return "column"
	case AutoFlowRowDense:
		return "row dense"
	case AutoFlowColumnDense:
		return "column dense"
	default:
		return fmt.Sprintf("auto-flow(%d)", uint8(f))
	}
}

// GridLineKind identifies how one boundary of a Grid item's placement is specified.
type GridLineKind uint8

const (
	GridLineAuto  GridLineKind = iota // "auto"
	GridLineIndex                     // 1-based positive or negative line index (Index != 0), optional Name
	GridLineName                      // named line or implicit "<area>-start"/"<area>-end"
	GridLineSpan                      // "span <Index>" (Index >= 1), optional Name
)

// GridLine specifies a start or end grid line on one axis.
type GridLine struct {
	Name  string
	Index int16
	Kind  GridLineKind
}

// LineAuto returns an automatic grid placement line.
func LineAuto() GridLine { return GridLine{Kind: GridLineAuto} }

// Line constructs a 1-based positive or negative grid line reference (n != 0).
func Line(n int16) GridLine { return GridLine{Kind: GridLineIndex, Index: n} }

// NamedLine constructs a named grid line reference.
func NamedLine(name string) GridLine { return GridLine{Kind: GridLineName, Name: name} }

// Span constructs a "span n" grid placement contribution (n >= 1).
func Span(n uint16) GridLine { return GridLine{Kind: GridLineSpan, Index: int16(n)} }

// SpanNamed constructs a "span n <name>" grid placement contribution.
func SpanNamed(n uint16, name string) GridLine {
	return GridLine{Kind: GridLineSpan, Index: int16(n), Name: name}
}

// LineRange specifies Start / End grid lines along one axis (GridRow or GridColumn).
type LineRange struct {
	Start GridLine
	End   GridLine
}

// AutoLineRange returns "auto / auto".
func AutoLineRange() LineRange { return LineRange{Start: LineAuto(), End: LineAuto()} }

// Style holds all CSS Grid Level 1, Flexbox Level 1, Block, and Box Alignment
// properties for a single node.
//
// Construct styles with [DefaultStyle] so CSS initial values (such as
// FlexShrink = 1 and zero margins) are populated explicitly. Note that
// BoxSizing defaults to [BoxSizingBorderBox] (see DECISIONS.md D3).
type Style struct {
	// Display & flow
	Display   Display
	Direction Direction
	BoxSizing BoxSizing
	Position  Position
	Overflow  Size[Overflow]

	// ScrollbarWidth reserves an inline-end / block-end gutter in abstract units
	// on axes whose Overflow is OverflowScroll.
	ScrollbarWidth float32

	// Box sizing & edges
	Size        Size[Dimension]
	MinSize     Size[Dimension]
	MaxSize     Size[Dimension]
	AspectRatio Option[float32] // width / height (> 0 when present)
	Inset       EdgeDims
	Padding     EdgeDims
	Border      EdgeDims
	Margin      EdgeDims

	// Gutters (shared by Grid and Flex)
	Gap Size[Dimension] // Width = column-gap, Height = row-gap

	// CSS Grid container properties
	GridTemplateColumns GridTemplate
	GridTemplateRows    GridTemplate
	GridTemplateAreas   []string
	GridAutoColumns     []TrackSize
	GridAutoRows        []TrackSize
	GridAutoFlow        GridAutoFlow

	// CSS Grid item placement properties
	GridRow    LineRange
	GridColumn LineRange
	GridArea   string // optional named template area shorthand (e.g. "price-chart")

	// CSS Flexbox container & item properties
	FlexDirection FlexDirection
	FlexWrap      FlexWrap
	FlexGrow      float32
	FlexShrink    float32
	FlexBasis     Dimension
	Order         int32

	// CSS Box Alignment properties
	JustifyContent ContentAlignment
	AlignContent   ContentAlignment
	JustifyItems   ItemAlignment
	AlignItems     ItemAlignment
	JustifySelf    ItemAlignment
	AlignSelf      ItemAlignment
}

// DefaultStyle returns a Style initialized with ntlayout v1 defaults:
// DisplayBlock, BoxSizingBorderBox, PositionRelative, OverflowVisible, Auto
// dimensions/insets, zero padding/border/margin/gap, FlexShrink = 1, FlexBasis = Auto.
func DefaultStyle() Style {
	return Style{
		Display:    DisplayBlock,
		Direction:  DirectionInherit,
		BoxSizing:  BoxSizingBorderBox,
		Position:   PositionRelative,
		Overflow:   NewSize(OverflowVisible, OverflowVisible),
		Size:       NewSize(Auto(), Auto()),
		MinSize:    NewSize(Auto(), Auto()),
		MaxSize:    NewSize(Auto(), Auto()),
		Inset:      EdgesAll(Auto()),
		Padding:    EdgesAll(Zero()),
		Border:     EdgesAll(Zero()),
		Margin:     EdgesAll(Zero()),
		Gap:        NewSize(Zero(), Zero()),
		GridRow:    AutoLineRange(),
		GridColumn: AutoLineRange(),
		FlexShrink: 1,
		FlexBasis:  Auto(),
	}
}
