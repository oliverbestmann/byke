package main

import (
	"embed"

	"github.com/chewxy/math32"
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/glm"
	"github.com/oliverbestmann/webgpu/wgpu"
)

//go:embed assets/*.wgsl
var shaderFS embed.FS

func shaderSource(name string) string {
	source, err := shaderFS.ReadFile("assets/" + name + ".wgsl")
	if err != nil {
		panic(err)
	}
	return string(source)
}

const (
	probeSize     = 256
	specularSize  = 256
	specularMips  = 7
	diffuseSize   = 16
	hdrFormat     = wgpu.TextureFormatRGBA16Float
	probeExposure = 9.7
)

// reflectionProbe is a live environment map. A camera in the middle of the room
// renders one cube face at a time. In the next frame, small passes filter that face
// for the different roughness levels and blend it into the maps that light the scene.
//
// The probe camera is lit by these maps too, so over a few rounds the light
// bounces around the room.
type reflectionProbe struct {
	raw, specular, diffuse *Texture
	faces                  [6]*RenderTexture

	frame int
	// number of faces rendered so far, and if the previous and this frame render one
	rendered          int
	previous, current bool
}

var _ = ValidateComponent[probeCamera]()

type probeCamera struct {
	Component[probeCamera]
}

// view directions of the cube map layers
var cubeFaces = [6][2]glm.Vec3f{
	{glm.V3f(1, 0, 0), glm.V3f(0, 1, 0)},
	{glm.V3f(-1, 0, 0), glm.V3f(0, 1, 0)},
	{glm.V3f(0, 1, 0), glm.V3f(0, 0, 1)},
	{glm.V3f(0, -1, 0), glm.V3f(0, 0, -1)},
	{glm.V3f(0, 0, -1), glm.V3f(0, 1, 0)},
	{glm.V3f(0, 0, 1), glm.V3f(0, 1, 0)},
}

func PluginProbe(app *App) {
	app.InsertResource(reflectionProbe{})
	app.AddSystems(PreStartup, setupProbeSystem)
	app.AddSystems(PostUpdate, aimProbeSystem)
	app.AddSystems(Render, System(filterProbeSystem).InSet(RenderPhasePrepareResources))
}

func newCube(ctx *RenderContext, label string, size, mipLevels uint32) *Texture {
	return NewTextureFromDesc(ctx, NewTextureDescriptor{
		TextureDescriptor: &wgpu.TextureDescriptor{
			Label:         label,
			Format:        hdrFormat,
			Usage:         wgpu.TextureUsageRenderAttachment | wgpu.TextureUsageTextureBinding,
			Dimension:     wgpu.TextureDimension2D,
			Size:          wgpu.Extent3D{Width: size, Height: size, DepthOrArrayLayers: 6},
			MipLevelCount: mipLevels,
			SampleCount:   1,
		},
		TextureViewDescriptor: &wgpu.TextureViewDescriptor{
			Label:           label,
			Format:          hdrFormat,
			Dimension:       wgpu.TextureViewDimensionCube,
			MipLevelCount:   mipLevels,
			ArrayLayerCount: 6,
			Aspect:          wgpu.TextureAspectAll,
		},
	})
}

func faceView(texture *Texture, face, mip uint32) *wgpu.TextureView {
	return texture.Texture.CreateView(&wgpu.TextureViewDescriptor{
		Label:           "Cube face",
		Format:          hdrFormat,
		Dimension:       wgpu.TextureViewDimension2D,
		BaseMipLevel:    mip,
		MipLevelCount:   1,
		BaseArrayLayer:  face,
		ArrayLayerCount: 1,
		Aspect:          wgpu.TextureAspectAll,
	})
}

func setupProbeSystem(commands *Commands, ctx *RenderContext, probe *reflectionProbe) {
	probe.raw = newCube(ctx, "Probe", probeSize, 9)
	probe.specular = newCube(ctx, "Probe specular", specularSize, specularMips)
	probe.diffuse = newCube(ctx, "Probe diffuse", diffuseSize, 1)

	for face := range probe.faces {
		probe.faces[face] = &RenderTexture{Texture: probe.raw, RenderView: faceView(probe.raw, uint32(face), 0)}
	}

	commands.Spawn(
		probeCamera{},
		Camera3d,
		Camera{Order: -2},
		HDR{},
		TonemappingNone,
		DebandDitherOff,
		Bloom{},
		Exposure{EV100: probeExposure},
		ClearColor{Color: nightColor},
		PerspectiveProjection{Fov: glm.DegToRad(90), Near: 0.05, Far: 100},
		RenderTarget{Texture: probe.faces[0]},
		RenderLayersOf(layerRoom, layerFloor),
		probe.light(),
	)
}

// light is the component that lights a camera with the probe
func (p *reflectionProbe) light() EnvironmentMapLight {
	return EnvironmentMapLight{
		DiffuseMap:  p.diffuse,
		SpecularMap: p.specular,
		// undo the exposure of the probe camera
		Intensity: 1.2 * math32.Exp2(probeExposure),
	}
}

func aimProbeSystem(
	probe *reflectionProbe,
	camera Single[struct {
		_         With[probeCamera]
		Camera    *Camera
		Transform *Transform
		Target    *RenderTarget
	}],
) {
	// after the first rounds, every second frame is enough
	probe.frame++
	probe.previous, probe.current = probe.current, probe.frame < 24 || probe.frame%2 == 0

	camera.Value.Camera.Inactive = !probe.current
	if !probe.current {
		return
	}

	face := probe.rendered % 6
	probe.rendered++

	camera.Value.Target.Texture = probe.faces[face]
	*camera.Value.Transform = TransformFromXYZ(0, bulbHeight, 0).LookingTo(cubeFaces[face][0], cubeFaces[face][1])
}

// filterProbeSystem filters the face that was rendered in the previous frame.
func filterProbeSystem(ctx *RenderContext, pipelines *PipelineCache, probe *reflectionProbe) {
	if !probe.previous {
		return
	}

	last := probe.rendered - 1
	if probe.current {
		last--
	}
	face := uint32(last % 6)

	// replace the content in the first rounds, then fade slowly
	alpha := uint32(256)
	if probe.rendered > 24 {
		alpha = 128
	}

	enc := ctx.CreateCommandEncoder(&wgpu.CommandEncoderDescriptor{Label: "Probe"})
	defer enc.Release()

	run := func(entry string, target *Texture, mip uint32) {
		pipeline := pipelines.Specialize(probePipeline{Entry: entry})

		view := faceView(target, face, mip)
		defer view.Release()

		bindGroup := ctx.CreateBindGroup(&wgpu.BindGroupDescriptor{
			Label:  "Probe",
			Layout: pipeline.BindGroupLayout(0),
			Entries: Sequential(
				BindingTextureView(probe.raw.TextureView),
				BindingSampler(probe.raw.Sampler),
			),
		})
		defer bindGroup.Release()

		pass := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
			Label: "Probe " + entry,
			ColorAttachments: []wgpu.RenderPassColorAttachment{{
				View:    view,
				LoadOp:  wgpu.LoadOpLoad,
				StoreOp: wgpu.StoreOpStore,
			}},
		})
		pass.SetPipeline(pipeline.Get())
		pass.SetBindGroup(0, bindGroup, nil)
		// the shader reads its parameters from the instance index
		pass.Draw(3, 1, 0, face|mip<<4|alpha<<8)
		pass.End()
	}

	for mip := range uint32(specularMips) {
		run("specular", probe.specular, mip)
	}
	run("diffuse", probe.diffuse, 0)

	ctx.Submit(enc.Finish(nil))
}

type probePipeline struct {
	Entry string
}

func (p probePipeline) Hash() Hash {
	h := HashFor[probePipeline]()
	h.Bool(p.Entry == "diffuse")
	return h
}

func (p probePipeline) Specialize(ctx PipelineContext) RenderPipelineDescriptor {
	module := ctx.Shader("probe", shaderSource("probe"), ShaderValues{})

	blend := wgpu.BlendComponent{
		SrcFactor: wgpu.BlendFactorSrcAlpha,
		DstFactor: wgpu.BlendFactorOneMinusSrcAlpha,
		Operation: wgpu.BlendOperationAdd,
	}

	return RenderPipelineDescriptor{
		Label: "Probe " + p.Entry,
		Layout: []wgpu.BindGroupLayoutDescriptor{SequentialLayout(
			BindingLayoutTextureCube(wgpu.TextureSampleTypeFloat, false),
			BindingLayoutSampler(wgpu.SamplerBindingTypeFiltering),
		)},
		Vertex: FullscreenShaderVertexState(module),
		Fragment: &wgpu.FragmentState{
			Module:     module,
			EntryPoint: p.Entry,
			Targets: []wgpu.ColorTargetState{{
				Format:    hdrFormat,
				Blend:     &wgpu.BlendState{Color: blend, Alpha: blend},
				WriteMask: wgpu.ColorWriteMaskAll,
			}},
		},
		Multisample: wgpu.MultisampleState{Count: 1, Mask: 0xffffffff},
	}
}
