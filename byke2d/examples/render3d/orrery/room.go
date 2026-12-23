package main

import (
	"math/rand/v2"

	"github.com/chewxy/math32"
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/glm"
	"github.com/oliverbestmann/webgpu/wgpu"
)

// The room is a round observatory with twelve bays, all units are meters. The bay
// at slitBay is open to the sky, the bay at doorBay has the door.
const (
	roomRadius = 7.5
	wallHeight = 4.5
	domeHeight = 6.0

	bays     = 12
	bayAngle = float32(2 * pi / bays)
	slitBay  = 3
	doorBay  = 9

	slitBottom = 0.26
	slitTop    = 1.25
)

const (
	// layerRoom is the only layer that the reflection probe sees
	layerRoom    = 0
	layerMachine = 1
	// layerFloor is not visible in the mirror image of the floor
	layerFloor = 2
	// layerAir is only visible to the camera for the dust, its image is in layerHaze
	layerAir  = 3
	layerHaze = 4
)

type palette struct {
	Brass, Gold, Copper, Steel, DarkBrass StandardMaterial

	MarbleLight, MarbleDark StandardMaterial
	// polished versions for the floor, which gets its reflections from the mirror
	FloorLight, FloorDark, FloorBrass StandardMaterial

	Wood, Plaster, Wall, Dome, Books, Black StandardMaterial
}

func metal(r, g, b, roughness float32) StandardMaterial {
	return StandardMaterial{
		BaseColor:           ColorLinearRGB(r, g, b),
		Metallic:            1,
		PerceptualRoughness: roughness,
	}
}

func plain(r, g, b, roughness float32) StandardMaterial {
	return StandardMaterial{BaseColor: ColorLinearRGB(r, g, b), PerceptualRoughness: roughness}
}

func loadPalette(assets *Assets) palette {
	texture := func(path string, linear bool) *Texture {
		return assets.TextureWithSettings(path, &LoadTextureSettings{
			TextureFromImageOptions: TextureFromImageOptions{
				Linear: linear,
				SamplerConfig: SamplerConfig{
					AddressModeU: wgpu.AddressModeRepeat,
					AddressModeV: wgpu.AddressModeRepeat,
				},
			},
		}).Await()
	}

	textured := func(material StandardMaterial, path string) StandardMaterial {
		material.Texture = texture(path, false)
		return material
	}

	wood := textured(plain(0.62, 0.5, 0.45, 1), "rosewood.jpg")
	wood.NormalTexture = texture("rosewood_normal.jpg", true)
	wood.RoughnessMetallicTexture = texture("rosewood_arm.jpg", true)
	// the blue channel of the texture is the metallic value
	wood.Metallic = 0
	wood.PerceptualRoughness = 0.9

	return palette{
		Brass:     metal(0.86, 0.60, 0.26, 0.24),
		Gold:      metal(1.0, 0.72, 0.30, 0.30),
		Copper:    metal(0.92, 0.47, 0.30, 0.26),
		Steel:     metal(0.58, 0.60, 0.64, 0.28),
		DarkBrass: metal(0.40, 0.27, 0.13, 0.42),

		MarbleLight: textured(plain(1.0, 0.92, 0.80, 0.35), "marble_light.jpg"),
		MarbleDark:  textured(plain(0.75, 0.8, 0.9, 0.3), "marble_dark.jpg"),

		FloorLight: textured(plain(0.95, 0.84, 0.70, 0.55), "marble_light.jpg"),
		FloorDark:  textured(plain(0.45, 0.55, 0.62, 0.55), "marble_dark.jpg"),
		FloorBrass: metal(0.86, 0.60, 0.26, 0.42),

		Wood:    wood,
		Plaster: plain(0.62, 0.55, 0.45, 0.85),
		Wall:    plain(0.20, 0.25, 0.20, 0.9),
		Dome:    plain(0.055, 0.115, 0.27, 0.75),
		Books:   plain(1, 1, 1, 0.55),
		Black:   plain(0.02, 0.02, 0.025, 0.6),
	}
}

// spawner builds static scenery on one render layer
type spawner struct {
	commands *Commands
	layer    uint32
}

func (s spawner) spawn(shape *shape, material StandardMaterial, tr Transform, extra ...ErasedComponent) EntityId {
	return s.spawnMesh(meshFor(shape, material), material, tr, extra...)
}

func (s spawner) spawnMesh(mesh *Mesh, material StandardMaterial, tr Transform, extra ...ErasedComponent) EntityId {
	components := []ErasedComponent{MeshInstance{Mesh: mesh}, material, tr, RenderLayersOf(s.layer)}
	return s.commands.Spawn(append(components, extra...)...).Id()
}

func meshFor(shape *shape, material StandardMaterial) *Mesh {
	if material.NormalTexture != nil {
		return shape.texturedMesh()
	}
	return shape.mesh()
}

// inBay places something at a distance from the center, with its front (+z)
// facing the center of the room.
func inBay(angle, radius, y float32) Transform {
	position := polar(radius, angle, y)
	return TransformFromXYZ(position.XYZ()).WithRotationY(glm.Rad(angle - pi/2))
}

func spawnRoom(commands *Commands, pal *palette) {
	rng := rand.New(rand.NewPCG(4, 9))
	s := spawner{commands: commands, layer: layerRoom}

	spawnFloor(spawner{commands: commands, layer: layerFloor}, pal)
	spawnWalls(s, pal)
	spawnColumns(s, pal)
	spawnDome(s, pal, rng)

	for _, bay := range []int{1, 2, 4, 5, 7, 11} {
		spawnBookcase(s, pal, rng, float32(bay)*bayAngle)
	}

	spawnDoor(s, pal)
}

// plate is a flat polygon that faces up, with coordinates like extrude
func plate(outline []glm.Vec2f, holes ...[]glm.Vec2f) *shape {
	mesh := Polygon(outline, holes...)
	points, triangles := mesh.Vertices(), mesh.Indices()

	s := &shape{}
	for _, p := range points {
		s.vertex(glm.V3f(p.X, 0, -p.Y), glm.V3f(0, 1, 0), p.Truncate().Scale(0.45))
	}

	for i := 0; i < len(triangles); i += 3 {
		a, b, c := triangles[i], triangles[i+1], triangles[i+2]
		if points[b].Sub(points[a]).Cross(points[c].Sub(points[a])).Z < 0 {
			b, c = c, b
		}
		s.idx = append(s.idx, a, b, c)
	}

	return s
}

// sector is a piece of a flat ring
func sector(inner, outer, from, to float32, steps int) *shape {
	var outline []glm.Vec2f
	for i := range steps + 1 {
		sin, cos := math32.Sincos(lerp(from, to, float32(i)/float32(steps)))
		outline = append(outline, glm.V2f(outer*cos, outer*sin))
	}
	for i := range steps + 1 {
		sin, cos := math32.Sincos(lerp(to, from, float32(i)/float32(steps)))
		outline = append(outline, glm.V2f(inner*cos, inner*sin))
	}
	return plate(outline)
}

func spawnFloor(s spawner, pal *palette) {
	light, dark, brass := &shape{}, &shape{}, &shape{}

	ring := func(target *shape, inner, outer float32) {
		target.add(plate(ellipse(outer, outer, 192), ellipse(inner, inner, 192)), NewTransform())
	}

	dir := func(radius, angle float32) glm.Vec2f {
		sin, cos := math32.Sincos(angle)
		return glm.V2f(radius*cos, radius*sin)
	}

	ring(dark, 1.0, 1.45)
	ring(brass, 1.45, 1.5)

	// compass star with 16 points, each half light and half dark
	const points = 16
	const starInner, starOuter = 1.5, 3.5

	tip := func(i int) float32 {
		switch {
		case i%4 == 0:
			return 3.42
		case i%2 == 0:
			return 2.95
		default:
			return 2.35
		}
	}

	var outline []glm.Vec2f
	for i := range points {
		angle := 2 * pi * float32(i) / points
		half := float32(pi / points)

		start, top, end := dir(1.72, angle-half), dir(tip(i), angle), dir(1.72, angle+half)
		outline = append(outline, top, end)

		base := dir(starInner, angle)
		light.add(plate([]glm.Vec2f{dir(starInner, angle-half), base, top, start}), NewTransform())
		dark.add(plate([]glm.Vec2f{base, dir(starInner, angle+half), end, top}), NewTransform())
	}

	field := plate(ellipse(starOuter, starOuter, 192), outline)
	s.spawn(field, pal.FloorField(), NewTransform())

	ring(brass, starOuter, 3.55)

	// degree ring with tick marks
	ring(dark, 3.55, 4.05)
	for i := range 144 {
		inner := float32(3.88)
		if i%12 == 0 {
			inner = 3.68
		}
		angle := 2 * pi * float32(i) / 144
		width := 0.012 / inner
		brass.add(sector(inner, 4.0, angle-width, angle+width, 1), TransformFromXYZ(0, 0.0008, 0))
	}
	ring(brass, 4.05, 4.1)

	// checker tiles, separated by thin brass strips at the bay borders
	const rows, columns = 6, 48
	radius := float32(4.1)
	for row := range rows {
		next := radius + 0.4 + 0.07*float32(row)
		for column := range columns {
			from := 2 * pi * float32(column) / columns
			tile := sector(radius, next, from, from+2*pi/columns, 4)

			// different pieces of marble for the neighbours
			for i := range tile.uv {
				tile.uv[i] = tile.uv[i].Add(glm.V2f(float32(row*7+column*3)*0.37, float32(column)*0.61))
			}

			if (row+column)%2 == 0 {
				light.add(tile, NewTransform())
			} else {
				dark.add(tile, NewTransform())
			}
		}
		radius = next
	}

	s.spawn(light, pal.FloorLight, NewTransform())
	s.spawn(dark, pal.FloorDark, NewTransform())
	s.spawn(brass, pal.FloorBrass, NewTransform())
}

// FloorField is the marble around the compass star
func (p *palette) FloorField() StandardMaterial {
	material := p.FloorDark
	material.BaseColor = ColorLinearRGB(0.25, 0.42, 0.55)
	return material
}

func spawnWalls(s spawner, pal *palette) {
	// profiles go down so that the front faces the center of the room
	wall := latheArc(v2(roomRadius, wallHeight, roomRadius, 0), 96, 0, 2*pi)
	s.spawn(wall, pal.Wall, NewTransform())

	// the cornice that carries the dome
	cornice := v2(
		7.5, 4.95, 6.92, 4.86, 6.92, 4.76, 6.98, 4.72, 7.02, 4.62, 7.12, 4.58,
		7.12, 4.44, 7.08, 4.42, 7.08, 4.20, 7.12, 4.18, 7.12, 4.08, 7.5, 4.05,
	)
	s.spawn(lathe(rounded(cornice, 0.03, 3), 192), pal.Plaster, NewTransform())

	bead := func(radius, tube, y float32) *shape {
		return torus(radius, tube, 192, 6).at(0, y, 0)
	}
	gold := bead(6.93, 0.028, 4.81).
		add(bead(7.1, 0.022, 4.57), NewTransform()).
		add(bead(7.1, 0.022, 4.19), NewTransform())

	dentils := &shape{}
	tooth := box(0.09, 0.09, 0.1, 0)
	for i := range 192 {
		dentils.add(tooth, inBay(2*pi*float32(i)/192, 7.07, 4.665))
	}
	s.spawn(dentils, pal.Plaster, NewTransform())

	// gold rosettes on the frieze
	rosette := lathe(v2(0, -0.02, 0.07, -0.02, 0.075, 0, 0.05, 0.014, 0.035, 0.008, 0.025, 0.02, 0, 0.03), 20)
	for i := range 48 {
		if i%4 == 2 {
			continue
		}
		tr := inBay(2*pi*float32(i)/48, 7.075, 4.31)
		tr.Rotation = tr.Rotation.Mul(glm.RotationXQuat(pi / 2))
		gold.add(rosette, tr)
	}
	s.spawn(gold, pal.Gold, NewTransform())

	// wood panels below the walls
	panel := &shape{}
	panel.add(box(3.7, 0.16, 0.08, 0.01), TransformFromXYZ(0, 0.08, 0.03))
	panel.add(box(3.7, 1.0, 0.04, 0), TransformFromXYZ(0, 0.55, 0))
	panel.add(box(3.7, 0.07, 0.12, 0.015), TransformFromXYZ(0, 1.08, 0.03))
	for i := range 4 {
		x := (float32(i) - 1.5) * 0.78
		frame := extrude(rect(0.66, 0.72), [][]glm.Vec2f{rect(0.5, 0.56)}, 0.05, 0.012)
		field := box(0.42, 0.04, 0.48, 0.015)
		upright := glm.RotationXQuat(pi / 2)
		panel.add(frame, TransformFromXYZ(x, 0.6, 0.03).WithRotation(upright))
		panel.add(field, TransformFromXYZ(x, 0.6, 0.02).WithRotation(upright))
	}

	panel.scaleUV(0.8)
	mesh := panel.texturedMesh()
	for bay := range bays {
		if bay != doorBay {
			s.spawnMesh(mesh, pal.Wood, inBay(float32(bay)*bayAngle, 7.2, 0))
		}
	}
}

func spawnColumns(s spawner, pal *palette) {
	base := lathe(rounded(v2(
		0.24, 0.12, 0.34, 0.12, 0.36, 0.16, 0.34, 0.2, 0.29, 0.22, 0.28, 0.26,
		0.31, 0.29, 0.3, 0.33, 0.25, 0.35,
	), 0.012, 3), 40)
	plinth := box(0.74, 0.12, 0.74, 0.015).at(0, 0.06, 0)

	// fluted shaft
	const flutes = 20
	var outline []glm.Vec2f
	for i := range flutes {
		for k := range 6 {
			depth := math32.Sin(pi * float32(k) / 5)
			angle := 2 * pi * (float32(i) + 0.1 + 0.8*float32(k)/5) / flutes
			radius := 0.245 - 0.024*depth
			sin, cos := math32.Sincos(angle)
			outline = append(outline, glm.V2f(radius*cos, radius*sin))
		}
	}
	shaft := extrude(outline, nil, 3.2, 0).at(0, 1.92, 0)

	stone := base.add(plinth, NewTransform()).add(shaft, NewTransform())
	stone.add(box(0.66, 0.07, 0.66, 0.012), TransformFromXYZ(0, 4.06, 0))
	stone.scaleUV(0.5)

	// capital: a bell with two rows of curled leaves
	capital := lathe(v2(0.25, 3.48, 0.275, 3.5, 0.275, 3.53, 0.25, 3.55, 0.25, 3.8, 0.29, 3.95, 0.36, 4.02, 0.3, 4.025), 40)
	for row := range 2 {
		for i := range 10 {
			angle := 2 * pi * (float32(i) + 0.5*float32(row)) / 10
			capital.add(leaf(0.15, 0.24), inBay(angle, 0.245, 3.55+0.2*float32(row)).RotateY(pi))
		}
	}
	for i := range 4 {
		angle := pi/4 + float32(i)*pi/2
		volute := torus(0.05, 0.02, 16, 6).add(sphere(0.026, 8), NewTransform())
		tr := inBay(angle, 0.37, 3.96)
		tr.Rotation = tr.Rotation.Mul(glm.RotationZQuat(pi / 2))
		capital.add(volute, tr)
	}

	stoneMesh, capitalMesh := stone.mesh(), capital.mesh()
	for i := range bays {
		tr := inBay((float32(i)+0.5)*bayAngle, 7.0, 0)
		s.spawnMesh(stoneMesh, pal.MarbleLight, tr)
		s.spawnMesh(capitalMesh, pal.Gold, tr)
	}
}

// leaf is an acanthus like leaf that grows up and curls towards +z
func leaf(width, height float32) *shape {
	const rows, half = 10, 2

	s := &shape{}
	surface := func(u, v float32) glm.Vec3f {
		// wavy border, pointed at the tip
		w := width * 0.5 * math32.Sqrt(max(0, 1-v*v*v)) * (0.86 + 0.14*math32.Cos(v*22))
		curl := v * v * v * 2.6
		y := height * (v - 0.25*curl*v*0.5)
		z := 0.02 + 0.28*height*curl*0.6 + 0.02*(1-u*u)
		return glm.V3f(u*w, y, z)
	}

	for _, side := range []float32{1, -1} {
		base := uint32(len(s.pos))
		for r := range rows + 1 {
			for c := -half; c <= half; c++ {
				u, v := float32(c)/half, float32(r)/rows
				du := surface(u+0.01, v).Sub(surface(u-0.01, v))
				dv := surface(u, min(v+0.01, 1)).Sub(surface(u, v-0.01))
				nrm := du.Cross(dv)
				if nrm.Length() < 1e-9 {
					nrm = glm.V3f(0, 0, 1)
				}
				s.vertex(surface(u, v), nrm.Normalize().Scale(side), glm.V2f(u, v))
			}
		}

		const n = 2*half + 1
		for r := range uint32(rows) {
			for c := range uint32(n - 1) {
				p := base + r*n + c
				if side > 0 {
					s.quad(p, p+1, p+n+1, p+n)
				} else {
					s.quad(p, p+n, p+n+1, p+1)
				}
			}
		}
	}

	return s
}

func domePoint(angle, elevation, offset float32) glm.Vec3f {
	sin, cos := math32.Sincos(elevation)
	return polar((roomRadius-offset)*cos, angle, wallHeight+(domeHeight-offset)*sin)
}

// domeNormal points into the room
func domeNormal(angle, elevation float32) glm.Vec3f {
	sin, cos := math32.Sincos(elevation)
	return polar(-cos/roomRadius, angle, -sin/domeHeight).Normalize()
}

func spawnDome(s spawner, pal *palette, rng *rand.Rand) {
	arc := func(from, to float32) []glm.Vec2f {
		var profile []glm.Vec2f
		for i := range 25 {
			sin, cos := math32.Sincos(lerp(to, from, float32(i)/24))
			profile = append(profile, glm.V2f(roomRadius*cos, wallHeight+domeHeight*sin))
		}
		return profile
	}

	slitFrom, slitTo := (slitBay-0.5)*bayAngle, (slitBay+0.5)*bayAngle

	dome := latheArc(arc(0, pi/2), 110, slitTo, slitFrom+2*pi)
	dome.add(latheArc(arc(0, slitBottom), 12, slitFrom, slitTo), NewTransform())
	dome.add(latheArc(arc(slitTop, pi/2), 12, slitFrom, slitTo), NewTransform())
	s.spawn(dome, pal.Dome, NewTransform())

	// ribs and rings
	gold := &shape{}
	for i := range bays {
		angle := (float32(i) + 0.5) * bayAngle
		var points []glm.Vec3f
		for k := range 41 {
			points = append(points, domePoint(angle, lerp(0.05, 1.45, float32(k)/40), 0.02))
		}
		gold.add(tube(points, 8, func(t float32) float32 { return lerp(0.06, 0.025, t) }), NewTransform())
	}

	for _, elevation := range []float32{slitBottom, 0.78, slitTop, 1.45} {
		sin, cos := math32.Sincos(elevation)
		hoop := torus((roomRadius-0.02)*cos, 0.028, 192, 6)
		if elevation == 0.78 {
			// do not close the slit
			profile := closed(ellipse(0.028, 0.028, 6))
			for i := range profile {
				profile[i].X += (roomRadius - 0.02) * cos
			}
			hoop = latheArc(profile, 176, slitTo, slitFrom+2*pi)
		}
		gold.add(hoop, TransformFromXYZ(0, wallHeight+(domeHeight-0.02)*sin, 0))
	}

	// a sun with rays in the middle of the dome
	sun := lathe(v2(0, -0.06, 0.2, -0.04, 0.24, 0, 0.2, 0.02), 40)
	var rays []glm.Vec2f
	for i := range 48 {
		sin, cos := math32.Sincos(2 * pi * float32(i) / 48)
		radius := []float32{0.32, 0.72, 0.32, 0.55}[i%4]
		rays = append(rays, glm.V2f(radius*cos, radius*sin))
	}
	gold.add(sun, TransformFromXYZ(0, wallHeight+domeHeight-0.03, 0))
	gold.add(extrude(rays, nil, 0.02, 0.006), TransformFromXYZ(0, wallHeight+domeHeight-0.03, 0))

	spawnStars(gold, rng)
	s.spawn(gold, pal.Gold, NewTransform(), NotShadowCaster{})

	// the opening is wider than the wall is thick
	frame := &shape{}
	for _, angle := range []float32{slitFrom, slitTo} {
		var points []glm.Vec3f
		for k := range 31 {
			points = append(points, domePoint(angle, lerp(slitBottom, slitTop, float32(k)/30), -0.06))
		}
		frame.add(tube(points, 8, constant(0.09)), NewTransform())
	}
	s.spawn(frame, pal.DarkBrass, NewTransform())
}

// constellations as x, y, size triples and pairs of connected stars
var constellations = []struct {
	stars []float32
	lines []int
}{
	{ // big dipper
		stars: []float32{-1.5, 0.35, 3, -0.95, 0.5, 3, -0.5, 0.3, 3, -0.1, 0.05, 2, 0.05, -0.4, 3, 0.75, -0.5, 3, 0.85, 0.05, 3},
		lines: []int{0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 3},
	},
	{ // orion
		stars: []float32{-0.5, 0.9, 4, 0.45, 0.8, 3, -0.15, 0.05, 3, 0, 0.1, 3, 0.15, 0.16, 3, -0.4, -0.75, 3, 0.55, -0.7, 4, 0.05, 1.15, 2},
		lines: []int{0, 1, 0, 2, 1, 4, 2, 3, 3, 4, 2, 5, 4, 6, 5, 6, 0, 7, 1, 7},
	},
	{ // cassiopeia
		stars: []float32{-1, 0.3, 3, -0.5, -0.2, 3, 0, 0.2, 3, 0.5, -0.3, 3, 1, 0.25, 3},
		lines: []int{0, 1, 1, 2, 2, 3, 3, 4},
	},
	{ // cygnus
		stars: []float32{0, 1, 4, 0, 0.45, 3, 0, -0.2, 2, 0, -0.95, 3, -0.8, 0.2, 3, 0.8, 0.25, 3, -1.15, -0.1, 2},
		lines: []int{0, 1, 1, 2, 2, 3, 1, 4, 1, 5, 4, 6},
	},
	{ // leo
		stars: []float32{-1.2, -0.3, 3, -0.7, 0.2, 3, -0.7, -0.25, 2, 0.5, 0.2, 3, 0.45, 0.55, 2, 0.75, 0.8, 2, 1, 0.65, 2, 0.6, -0.35, 4},
		lines: []int{0, 1, 1, 3, 0, 2, 2, 1, 3, 4, 4, 5, 5, 6, 3, 7, 7, 2},
	},
	{ // scorpius
		stars: []float32{0.9, 0.9, 2, 0.75, 0.5, 3, 0.8, 0.15, 2, 0.35, 0.3, 4, 0.1, -0.2, 2, -0.05, -0.7, 2, -0.5, -0.9, 2, -0.95, -0.65, 2, -0.8, -0.3, 3},
		lines: []int{0, 1, 1, 2, 1, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7, 8},
	},
}

func spawnStars(gold *shape, rng *rand.Rand) {
	star := func(points int, inner float32) *shape {
		corner := func(i int) glm.Vec3f {
			radius := []float32{1, inner}[i%2]
			sin, cos := math32.Sincos(pi * float32(i) / float32(points))
			return glm.V3f(radius*cos, 0, -radius*sin)
		}

		// a flat pyramid
		s, top := &shape{}, glm.V3f(0, 0.3, 0)
		for i := range 2 * points {
			a, b := corner(i), corner(i+1)
			nrm := a.Sub(top).Cross(b.Sub(top)).Normalize()
			s.idx = append(s.idx, s.vertex(top, nrm, glm.Vec2f{}), s.vertex(a, nrm, glm.Vec2f{}), s.vertex(b, nrm, glm.Vec2f{}))
		}
		return s
	}

	small, large := star(5, 0.42), star(8, 0.38)

	place := func(shape *shape, angle, elevation, size float32) {
		position := domePoint(angle, elevation, 0.012)
		normal := domeNormal(angle, elevation)
		spin := glm.RotationYQuat(glm.Rad(rng.Float32() * 2 * pi))
		gold.add(shape, TransformFromXYZ(position.XYZ()).
			WithRotation(glm.QuatFromRotationArc(glm.V3f(0, 1, 0), normal).Mul(spin)).
			WithScaleXYZ(size, size, size))
	}

	inSlit := func(angle, elevation float32) bool {
		bay := math32.Mod(angle/bayAngle+0.5, bays)
		return bay > slitBay-0.02 && bay < slitBay+1.02 && elevation > slitBottom-0.03 && elevation < slitTop+0.03
	}

	for range 700 {
		angle := rng.Float32() * 2 * pi
		// uniform on the sphere
		elevation := math32.Asin(0.06 + 0.92*rng.Float32())
		if !inSlit(angle, elevation) {
			place(small, angle, elevation, 0.012+0.022*rng.Float32()*rng.Float32())
		}
	}

	for i := range 2 * len(constellations) {
		c := constellations[i%len(constellations)]
		bay := i
		if bay >= slitBay {
			bay++
		}
		if bay >= bays {
			break
		}

		center := float32(bay) * bayAngle
		middle := float32(0.42)
		if i%2 == 1 {
			middle = 0.62
		}

		at := func(star int) (angle, elevation float32) {
			x, y := c.stars[star*3], c.stars[star*3+1]
			elevation = middle + y*0.17
			angle = center + x*0.19/math32.Cos(elevation)
			return angle, elevation
		}

		for k := range len(c.stars) / 3 {
			angle, elevation := at(k)
			place(large, angle, elevation, 0.026*c.stars[k*3+2])
		}

		for k := 0; k < len(c.lines); k += 2 {
			a0, e0 := at(c.lines[k])
			a1, e1 := at(c.lines[k+1])
			var points []glm.Vec3f
			for step := range 9 {
				t := lerp(0.08, 0.92, float32(step)/8)
				points = append(points, domePoint(lerp(a0, a1, t), lerp(e0, e1, t), 0.008))
			}
			gold.add(tube(points, 5, constant(0.006)), NewTransform())
		}
	}
}

var bookColors = []Color{
	ColorLinearRGB(0.20, 0.025, 0.02),
	ColorLinearRGB(0.26, 0.06, 0.02),
	ColorLinearRGB(0.02, 0.08, 0.05),
	ColorLinearRGB(0.02, 0.04, 0.12),
	ColorLinearRGB(0.16, 0.085, 0.035),
	ColorLinearRGB(0.32, 0.22, 0.11),
	ColorLinearRGB(0.06, 0.03, 0.05),
	ColorLinearRGB(0.09, 0.09, 0.08),
}

func spawnBookcase(s spawner, pal *palette, rng *rand.Rand, angle float32) {
	const width, height, depth = 2.76, 3.5, 0.36
	const columns, rows = 3, 7
	const cellWidth, cellHeight = width / columns, (height - 0.3) / rows

	wood, books, bands := &shape{}, &shape{}, &shape{}

	wood.add(box(width+0.1, 0.14, depth+0.06, 0.012), TransformFromXYZ(0, 0.07, 0))
	wood.add(box(width+0.06, 0.06, depth+0.06, 0.012), TransformFromXYZ(0, height-0.03, 0))
	wood.add(box(width+0.2, 0.07, depth+0.2, 0.02), TransformFromXYZ(0, height+0.03, 0))
	wood.add(box(width, height, 0.03, 0), TransformFromXYZ(0, height/2, -depth/2))
	for i := range columns + 1 {
		upright := box(0.05, height-0.1, depth, 0.006)
		wood.add(upright, TransformFromXYZ(-width/2+float32(i)*cellWidth, height/2, 0))
	}

	book := func(w, h, d float32) *shape {
		// only the visible sides, with a rounded spine
		outline := v2(-w/2, -d/2, w/2, -d/2, w/2, d/2, -w/2, d/2)
		return extrude(rounded(closed(outline), w*0.3, 1)[:8], nil, h, 0)
	}

	for row := range rows {
		y := 0.14 + float32(row)*cellHeight
		if row > 0 {
			wood.add(box(width, 0.03, depth-0.02, 0.004), TransformFromXYZ(0, y-0.015, 0))
		}

		for column := range columns {
			x := -width/2 + float32(column)*cellWidth + 0.035
			end := x + cellWidth - 0.07

			color := bookColors[rng.IntN(len(bookColors))]
			tall := lerp(0.27, 0.36, rng.Float32())
			thick := lerp(0.028, 0.055, rng.Float32())

			for x < end-0.03 {
				// books come in sets
				if rng.Float32() < 0.22 {
					color = bookColors[rng.IntN(len(bookColors))]
					tall = lerp(0.24, 0.37, rng.Float32())
					thick = lerp(0.022, 0.06, rng.Float32())
				}
				if rng.Float32() < 0.03 {
					x += lerp(0.05, 0.2, rng.Float32())
				}

				w := min(thick, end-x)
				d := lerp(0.22, 0.27, rng.Float32())
				z := 0.13 - d/2 + 0.02*rng.Float32()
				shade := lerp(0.75, 1.25, rng.Float32())

				tr := TransformFromXYZ(x+w/2, y+tall/2, z)
				if rng.Float32() < 0.05 && x+0.12 < end {
					lean := float32(0.16)
					tr = TransformFromXYZ(x+w/2+0.03, y+tall/2, z).WithRotationZ(glm.Rad(lean))
					x += 0.06
				}

				r, g, b, _ := color.Components()
				books.add(book(w, tall, d).paint(ColorLinearRGB(r*shade, g*shade, b*shade)), tr)

				if thick > 0.042 {
					band := box(w*0.86, 0.005, d+0.004, 0)
					for _, f := range []float32{-0.33, 0.33} {
						local := tr
						local.Translation = local.Translation.Add(tr.Rotation.Transform(glm.V3f(0, f*tall, 0)))
						bands.add(band, local)
					}
				}

				x += w + 0.002
			}
		}
	}

	wood.scaleUV(0.7)

	tr := inBay(angle, 6.93, 0)
	s.spawn(wood, pal.Wood, tr)
	s.spawn(books, pal.Books, tr)
	s.spawn(bands, metal(0.45, 0.28, 0.1, 0.55), tr)
}

func spawnDoor(s spawner, pal *palette) {
	upright := glm.RotationXQuat(pi / 2)

	wood := &shape{}
	for _, side := range []float32{-1, 1} {
		wood.add(box(0.8, 2.9, 0.06, 0.008), TransformFromXYZ(side*0.405, 1.45, 0))
		for k := range 3 {
			y := []float32{0.45, 1.45, 2.4}[k]
			h := []float32{0.62, 1.0, 0.7}[k]
			frame := extrude(rect(0.6, h), [][]glm.Vec2f{rect(0.48, h-0.12)}, 0.05, 0.012)
			wood.add(frame, TransformFromXYZ(side*0.405, y, 0.035).WithRotation(upright))
			wood.add(box(0.4, 0.05, h-0.2, 0.018), TransformFromXYZ(side*0.405, y, 0.025).WithRotation(upright))
		}
		wood.add(box(0.2, 3.1, 0.16, 0.015), TransformFromXYZ(side*0.93, 1.55, 0))
	}
	wood.add(box(2.3, 0.24, 0.24, 0.02), TransformFromXYZ(0, 3.2, 0))
	wood.scaleUV(0.8)

	knob := &shape{}
	for _, side := range []float32{-1, 1} {
		knob.add(sphere(0.035, 16), TransformFromXYZ(side*0.07, 1.3, 0.09))
		knob.add(box(0.06, 0.2, 0.012, 0.004), TransformFromXYZ(side*0.07, 1.27, 0.035))
	}

	tr := inBay(doorBay*bayAngle, 7.2, 0)
	s.spawn(wood, pal.Wood, tr)
	s.spawn(knob, pal.Brass, tr)
}
