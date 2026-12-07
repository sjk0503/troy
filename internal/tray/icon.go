package tray

import (
	"image"
	"image/color"
	"math"
)

// The icon is drawn, not stored: a picture made for 1,024 pixels turns to mush at 16, and an
// icon in the taskbar needs exactly the size the screen asks for. The shape is the one of
// Resources/AppIcon-1024.png, measured there: a ring and three dots joined by lines, on a
// rounded square with a purple gradient. At small sizes the lines and the hole of the ring
// are kept at least about a pixel wide, so they stay visible.

// iconStyle is how the glyph is drawn.
type iconStyle int

const (
	// The app icon: a white glyph on the purple rounded square. For the Windows notification
	// area and Linux trays, which show programs in their colours.
	styleApp iconStyle = iota
	// The glyph alone in black, everything else transparent: a template image, which macOS
	// colours for the menu bar itself.
	styleTemplate
)

// The glyph in a unit square, measured on the 1,024-pixel icon: its width (491 pixels there)
// is 1, and it is centred vertically.
var (
	ringCenter          = point{0.330, 0.4185}
	ringOuter, ringHole = 0.214, 0.0774
	dots                = []circle{
		{point{0.798, 0.1334}, 0.118}, // top right
		{point{0.870, 0.685}, 0.130},  // right
		{point{0.106, 0.879}, 0.106},  // bottom left
	}
	// Lines from the ring's centre to the dots, and between the two dots on the right.
	lineWidth = 0.073
)

// The rounded square, measured the same way: the square fills the icon, with a corner radius
// of 0.223 of its side, and the gradient runs from top to bottom.
var (
	gradientTop    = color.NRGBA{0x8d, 0x65, 0xdf, 0xff}
	gradientBottom = color.NRGBA{0x1e, 0x1b, 0x5f, 0xff}
)

type point struct{ x, y float64 }

type circle struct {
	center point
	radius float64
}

// drawIcon draws the icon at size × size pixels.
func drawIcon(size int, style iconStyle) *image.NRGBA {
	picture := image.NewNRGBA(image.Rect(0, 0, size, size))
	if size <= 0 {
		return picture
	}
	pixels := float64(size)

	// Where the glyph goes: most of the square for the app style (the tray shows it small,
	// so it gets more room than in the app icon), all but a margin for the template.
	glyphSide := pixels * 0.72
	if style == styleTemplate {
		glyphSide = pixels * 0.94
	}
	left := (pixels - glyphSide) / 2
	top := (pixels - glyphSide) / 2
	at := func(p point) point { return point{left + p.x*glyphSide, top + p.y*glyphSide} }
	// No line, hole or dot thinner than this many pixels.
	least := func(value, minimum float64) float64 { return math.Max(value*glyphSide, minimum) }

	ring := circle{at(ringCenter), least(ringOuter, 2.4)}
	hole := least(ringHole, 0.9)
	if hole > ring.radius-1 {
		hole = ring.radius - 1
	}
	var shapes []circle
	for _, dot := range dots {
		shapes = append(shapes, circle{at(dot.center), least(dot.radius, 1.3)})
	}
	halfLine := least(lineWidth, 1.15) / 2
	lines := [][2]point{
		{ring.center, shapes[0].center},
		{ring.center, shapes[1].center},
		{shapes[0].center, shapes[1].center},
		{ring.center, shapes[2].center},
	}
	inGlyph := func(p point) bool {
		if distance(p, ring.center) < hole {
			return false
		}
		if distance(p, ring.center) <= ring.radius {
			return true
		}
		for _, dot := range shapes {
			if distance(p, dot.center) <= dot.radius {
				return true
			}
		}
		for _, line := range lines {
			if distanceToSegment(p, line[0], line[1]) <= halfLine {
				return true
			}
		}
		return false
	}
	corner := pixels * 0.223
	inSquare := func(p point) bool { return inRoundedSquare(p, pixels, corner) }

	// Every pixel is sampled on a grid of 4 × 4 points: the share of points inside a shape is
	// how much of the pixel it covers.
	const grid = 4
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			square, glyph := 0, 0
			for sy := 0; sy < grid; sy++ {
				for sx := 0; sx < grid; sx++ {
					p := point{float64(x) + (float64(sx)+0.5)/grid, float64(y) + (float64(sy)+0.5)/grid}
					if style == styleApp && !inSquare(p) {
						continue
					}
					square++
					if inGlyph(p) {
						glyph++
					}
				}
			}
			const samples = grid * grid
			switch style {
			case styleTemplate:
				picture.SetNRGBA(x, y, color.NRGBA{0, 0, 0, uint8(glyph * 255 / samples)})
			default:
				if square == 0 {
					continue
				}
				// The gradient at this row, then white where the glyph covers the pixel.
				background := mix(gradientTop, gradientBottom, (float64(y)+0.5)/pixels)
				share := float64(glyph) / float64(square)
				shade := mix(background, color.NRGBA{0xff, 0xff, 0xff, 0xff}, share)
				shade.A = uint8(square * 255 / samples)
				picture.SetNRGBA(x, y, shade)
			}
		}
	}
	return picture
}

func distance(a, b point) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }

// distanceToSegment is how far p is from the line between a and b.
func distanceToSegment(p, a, b point) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	length := dx*dx + dy*dy
	if length == 0 {
		return distance(p, a)
	}
	along := math.Max(0, math.Min(1, ((p.x-a.x)*dx+(p.y-a.y)*dy)/length))
	return distance(p, point{a.x + along*dx, a.y + along*dy})
}

// inRoundedSquare reports whether p lies in the square from 0 to side with corners of radius r.
func inRoundedSquare(p point, side, r float64) bool {
	if p.x < 0 || p.y < 0 || p.x > side || p.y > side {
		return false
	}
	// The nearest point of the inner square whose corners are the centres of the arcs.
	cx := math.Max(r, math.Min(side-r, p.x))
	cy := math.Max(r, math.Min(side-r, p.y))
	return distance(p, point{cx, cy}) <= r
}

func mix(from, to color.NRGBA, share float64) color.NRGBA {
	share = math.Max(0, math.Min(1, share))
	channel := func(a, b uint8) uint8 { return uint8(math.Round(float64(a) + (float64(b)-float64(a))*share)) }
	return color.NRGBA{channel(from.R, to.R), channel(from.G, to.G), channel(from.B, to.B), channel(from.A, to.A)}
}
