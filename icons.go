package main

import qt "github.com/mappu/miqt/qt6"

const (
	iconLight = "#f2f2f2"
	iconDim   = "#6a6a6a"
	iconDark  = "#0b0d12"
	iconOn    = "#33ccff"
)

func glyph(name, color string) *qt.QPixmap {
	const scale = 3
	pm := qt.NewQPixmap2(24*scale, 24*scale)
	pm.FillWithFillColor(qt.NewQColor2(qt.Transparent))
	p := qt.NewQPainter2(pm.QPaintDevice)
	defer p.End()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	p.Scale(scale, scale)
	brush := qt.NewQBrush3(qt.NewQColor6(color))
	path := qt.NewQPainterPath()
	poly := func(pts ...float64) {
		path.MoveTo2(pts[0], pts[1])
		for i := 2; i < len(pts); i += 2 {
			path.LineTo2(pts[i], pts[i+1])
		}
		path.CloseSubpath()
	}
	switch name {
	case "play":
		poly(8, 5, 19.5, 12, 8, 19)
	case "pause":
		path.AddRoundedRect2(6.5, 5, 4, 14, 1, 1)
		path.AddRoundedRect2(13.5, 5, 4, 14, 1, 1)
	case "next":
		poly(5.5, 6, 15, 12, 5.5, 18)
		path.AddRoundedRect2(16, 6, 2.5, 12, 1, 1)
	case "prev":
		poly(18.5, 6, 9, 12, 18.5, 18)
		path.AddRoundedRect2(5.5, 6, 2.5, 12, 1, 1)
	case "heart":
		path.MoveTo2(12, 20.5)
		path.CubicTo2(4, 14.5, 3, 11, 3, 8.5)
		path.CubicTo2(3, 5.5, 5.5, 4, 7.5, 4)
		path.CubicTo2(9.5, 4, 11, 5, 12, 6.5)
		path.CubicTo2(13, 5, 14.5, 4, 16.5, 4)
		path.CubicTo2(18.5, 4, 21, 5.5, 21, 8.5)
		path.CubicTo2(21, 11, 20, 14.5, 12, 20.5)
	case "lyrics":
		path.AddRoundedRect2(4, 6, 16, 2.4, 1.2, 1.2)
		path.AddRoundedRect2(4, 10.8, 11, 2.4, 1.2, 1.2)
		path.AddRoundedRect2(4, 15.6, 14, 2.4, 1.2, 1.2)
	case "back":
		path.MoveTo2(11, 6)
		path.LineTo2(5, 12)
		path.LineTo2(11, 18)
		path.MoveTo2(5, 12)
		path.LineTo2(19, 12)
		p.StrokePath(path, qt.NewQPen8(brush, 2, qt.SolidLine, qt.RoundCap, qt.RoundJoin))
		return pm
	}
	p.FillPath(path, brush)
	return pm
}

func newIcon(name, color, checked string) *qt.QIcon {
	ic := qt.NewQIcon2(glyph(name, color))
	if checked != "" {
		ic.AddPixmap3(glyph(name, checked), qt.QIcon__Normal, qt.QIcon__On)
	}
	return ic
}

func iconButton(name, color, checked string) *qt.QPushButton {
	b := qt.NewQPushButton2()
	b.SetIcon(newIcon(name, color, checked))
	b.SetIconSize(qt.NewQSize2(20, 20))
	b.SetFocusPolicy(qt.NoFocus)
	return b
}
