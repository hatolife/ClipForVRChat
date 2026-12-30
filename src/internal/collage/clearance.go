package collage

import (
	"image"
	"math"
)

// A half-plane is stored as an inward unit normal with signed distance
// nx*x+ny*y+d. Every panel is the intersection of its ancestor half-planes.
type edge struct{ nx, ny, d float64 }

func cutEdge(r image.Rectangle, c Cut, slope float64, side int) edge {
	nx, ny := 1., -slope
	x, y := float64(r.Min.X)+float64(r.Dx())*c.Position, float64(r.Min.Y)+float64(r.Dy())/2
	if c.Horizontal {
		nx, ny = ny, nx
		x, y = float64(r.Min.X)+float64(r.Dx())/2, float64(r.Min.Y)+float64(r.Dy())*c.Position
	}
	norm := math.Hypot(nx, ny)
	if side == 0 {
		norm = -norm
	}
	nx /= norm
	ny /= norm
	return edge{nx, ny, -nx*x - ny*y - float64(c.Width)/2}
}

// Inset every edge by the same radius, then bisect to the largest radius
// for which the polygon is nonempty. For a segment of equivalent centers
// use its midpoint so a long frame never favors one end.
func clearanceCenter(box image.Rectangle, edges []edge, fallback center) center {
	x, y := float64(box.Min.X), float64(box.Min.Y)
	w, h := float64(box.Dx()), float64(box.Dy())
	lo, hi := 0., min(w, h)/2
	best := fallback
	for range 26 {
		radius := (lo + hi) / 2
		poly := []center{{x + radius, y + radius}, {x + w - radius, y + radius}, {x + w - radius, y + h - radius}, {x + radius, y + h - radius}}
		for _, e := range edges {
			var out []center
			a := poly[len(poly)-1]
			da := e.nx*a.x + e.ny*a.y + e.d - radius
			for _, b := range poly {
				db := e.nx*b.x + e.ny*b.y + e.d - radius
				if (da < 0) != (db < 0) {
					t := da / (da - db)
					out = append(out, center{a.x + t*(b.x-a.x), a.y + t*(b.y-a.y)})
				}
				if db >= 0 {
					out = append(out, b)
				}
				a, da = b, db
			}
			poly = out
			if len(poly) == 0 {
				break
			}
		}
		if len(poly) == 0 {
			hi = radius
			continue
		}
		lo = radius
		left, right, top, bottom := x+w, x, y+h, y
		for _, v := range poly {
			left = min(left, v.x)
			right = max(right, v.x)
			top = min(top, v.y)
			bottom = max(bottom, v.y)
		}
		best = center{(left+right)/2 - x, (top+bottom)/2 - y}
	}
	return best
}
