package byke2d

import (
	"bytes"
	"cmp"
	_ "embed"
	"fmt"
	"iter"
	"reflect"

	"github.com/oliverbestmann/byke"
	"github.com/oliverbestmann/byke/byke2d/glm"
	"github.com/oliverbestmann/byke/byke2d/wgsl"
	"github.com/oliverbestmann/byke/internal/query"
	"github.com/oliverbestmann/webgpu/wgpu"
)

var _ = byke.ValidateComponent[MeshViewBindGroup]()

func pluginMesh3d(app *byke.App) {
	app.InitResource[ExtractedMeshes]()
	app.InitResource[meshInstances]()
	app.InitResource[MeshBindGroups]()
	app.InitResource[skinUniforms]()
	app.InitResource[morphUniforms]()
	app.InitResource[meshPipelineCache]()

	app.AddSystems(byke.Startup, setupBrdfLookupTableSystem)

	app.AddSystems(Render, byke.System(queueMeshInstancesSystem).InSet(RenderPhaseQueue))

	app.AddSystems(Render, byke.System(prepareMeshPipelinesSystems).InSet(RenderPhasePrepare))

	app.AddSystems(Render, byke.System(prepareSkinsUniformsSystem).InSet(RenderPhasePrepareResources))

	app.AddSystems(Render, byke.System(prepareMorphUniformsSystem).InSet(RenderPhasePrepareResources))

	app.AddSystems(Render, byke.System(prepareMeshViewBindGroupSystem).InSet(RenderPhasePrepareBindGroups))
	app.AddSystems(Render, byke.System(prepareMeshBindGroupSystem).InSet(RenderPhasePrepareBindGroups))

	app.AddSystems(Render, byke.System(clearExtractedMeshesSystem).InSet(RenderPhaseCleanup))

	// need to sync the Weights to the actual mesh node
	app.AddSystems(PreRender, syncMeshMorphWeightsSystem)

	app.AddPlugin(PluginMaterial[StandardMaterial, *StandardMaterial])
	app.AddPlugin(PluginMaterial[ColorMaterial, *ColorMaterial])

	app.AddPlugin(ComponentUniformsPlugin[EnvironmentMapLight])
}

type ExtractedMeshes struct {
	Meshes []ExtractedMesh
}

func extractMeshesWithMaterialSystem[M Material](
	meshes *ExtractedMeshes,
	materials *Area[M],
	meshQuery byke.Query[struct {
		EntityId        byke.EntityId
		Mesh            query.Ref[MeshInstance]
		Transform       GlobalTransform
		Material        M
		RenderLayers    byke.Option[RenderLayers]
		CustomShader    byke.Option[CustomShader]
		SkinnedMesh     byke.Option[SkinnedMesh]
		Lightmap        byke.Option[Lightmap]
		HasMorphWeights byke.Has[meshMorphWeights]
		NotShadowCaster byke.Has[NotShadowCaster]
		Visibility      ComputedVisibility
		MeshAABB        AABB
	}],
) {
	for item := range meshQuery.Items() {
		if !item.Visibility.Visible {
			continue
		}

		mesh := item.Mesh.Value

		var skin ExtractedSkin
		if sm, ok := item.SkinnedMesh.Get(); ok {
			skin.EntityId = item.EntityId
			skin.Joints = sm.Joints
			skin.InverseBind = sm.InverseBind
		}

		worldCenter, worldHalf := item.MeshAABB.Transformed(&item.Transform.Affine)

		meshes.Meshes = append(meshes.Meshes, ExtractedMesh{
			Mesh:             mesh.Mesh,
			AABB:             item.MeshAABB,
			WorldCenter:      worldCenter,
			WorldHalf:        worldHalf,
			Transform:        item.Transform.Affine,
			Material:         any(materials.Alloc(item.Material)).(Material),
			RenderLayers:     item.RenderLayers.Or(renderLayerZero),
			Lightmap:         item.Lightmap.OrZero().Image,
			HashMorphWeights: item.HasMorphWeights.Exists(),
			NotShadowCaster:  item.NotShadowCaster.Exists(),
			EntityId:         item.EntityId,
			Skin:             skin,
		})
	}
}

func clearExtractedMeshesSystem(
	meshes *ExtractedMeshes,
) {
	clear(meshes.Meshes)
	meshes.Meshes = meshes.Meshes[:0]
}

type MeshKey struct {
	MatType  reflect.Type
	MatKey   MaterialBindGroupId
	Layout   *VertexLayout
	Mesh     *Mesh
	Lightmap *Texture
}

func (m MeshKey) CompareTo(other any) int {
	o, ok := other.(MeshKey)
	if !ok {
		return compareByType(m, other)
	}

	if rc := compareType(m.MatType, o.MatType); rc != 0 {
		return rc
	}

	if rc := compareByAddress(m.Layout, o.Layout); rc != 0 {
		return rc
	}

	if rc := cmp.Compare(m.MatKey, o.MatKey); rc != 0 {
		return rc
	}

	if rc := compareByAddress(m.Mesh, o.Mesh); rc != 0 {
		return rc
	}

	return compareByAddress(m.Lightmap, o.Lightmap)
}

type meshRenderPhaseItem struct{}

func queueMeshInstancesSystem(
	meshes *ExtractedMeshes,
	meshKeyArea *byke.Local[Area[MeshKey]],
	viewsQuery byke.Query[struct {
		Camera       Camera
		Transform    GlobalTransform
		Transform2   Transform
		RenderLayers RenderLayers
		Uniforms     ViewUniforms
		RenderPhase  *BinnedRenderPhase[Opaque]
		Transparent  *SortableRenderPhase[Transparent]
	}],
) {
	meshKeyArea.Value.Tick()

	for view := range viewsQuery.Items() {
		if view.Camera.Inactive {
			continue
		}

		// forward axis of camera, i.e. view direction
		forwardCameraAxis := view.Transform.Affine.
			Transform(glm.V4f(0, 0, -1, 0)).
			Truncate().
			Normalize()

		// position of camera in world space
		cameraPositionInWorld := view.Transform.Affine.Translation()

		frustum := FrustumFromClip(view.Uniforms.WorldToScreen)

		for idx := range meshes.Meshes {
			sp := &meshes.Meshes[idx]
			if !view.RenderLayers.Intersects(sp.RenderLayers) || sp.OutsideView(&frustum) {
				continue
			}

			renderItem := meshRenderItem(idx)

			if sp.Material.BindGroup().OrderIndependent {
				view.RenderPhase.Append(renderItem, meshKeyOf(sp))

			} else {
				// transform center of aabb from local space to world space
				aabbCenterInLocal := sp.AABB.Center().Extend(1.0)
				aabbCenterInWorld := sp.Transform.
					Transform(aabbCenterInLocal).
					Truncate()

				distanceToCameraSq := forwardCameraAxis.Dot(
					aabbCenterInWorld.Sub(cameraPositionInWorld),
				)

				// will be sorting ascending, but we want to draw the largest
				// distance first
				distanceToCameraSq *= -1

				view.Transparent.Append(renderItem, distanceToCameraSq)
			}
		}
	}
}

func meshRenderItem(extractedIndex int) RenderItem {
	return RenderItem{
		Type:           &meshRenderPhaseItem{},
		Draw:           drawMeshesBatch,
		ExtractedIndex: uint32(extractedIndex),
	}
}

func meshKeyOf(mesh *ExtractedMesh) MeshKey {
	return MeshKey{
		MatType:  reflect.TypeOf(mesh.Material),
		MatKey:   mesh.Material.BindGroup().Id,
		Layout:   mesh.Mesh.VertexLayout(),
		Mesh:     mesh.Mesh,
		Lightmap: mesh.Lightmap,
	}
}

type meshPipelineCacheKey struct {
	View   byke.EntityId
	Entity byke.EntityId
}

type meshPipelineCache struct {
	tickCache[meshPipelineCacheKey, Pipeline]
}

// prepareMeshPipelinesSystems specializes the pipelines of the queued meshes. The draw of
// a binned batch uses the pipeline of its first item, so only those need one.
func prepareMeshPipelinesSystems(
	meshes ExtractedMeshes,
	pipelines *PipelineCache,
	cache *meshPipelineCache,
	viewsQuery byke.Query[struct {
		ViewId              byke.EntityId
		ViewTarget          ViewTarget
		EnvironmentMapLight byke.Has[EnvironmentMapLight]
		Phase               *BinnedRenderPhase[Opaque]
		Transparent         *SortableRenderPhase[Transparent]
	}],
	shadowViewsQuery byke.Query[struct {
		_      byke.With[ShadowView]
		ViewId byke.EntityId
		Phase  *BinnedRenderPhase[Shadow]
	}],
) {
	cache.Tick()

	for view := range viewsQuery.Items() {
		configFor := func(mesh *ExtractedMesh) meshPipelineConfig {
			return meshPipelineConfig{
				Format:       view.ViewTarget.Format,
				SampleCount:  view.ViewTarget.SampleCount,
				Skinned:      mesh.Skin.IsSet(),
				Morph:        mesh.HashMorphWeights,
				HasLightmap:  mesh.Lightmap != nil,
				VertexLayout: mesh.Mesh.VertexLayout(),
				BindGroup:    mesh.Material.BindGroup(),
				MeshView: MeshViewBindGroupLayoutOptions{
					EnvironmentMapLight: view.EnvironmentMapLight.Exists(),
					Shadows:             true,
				},
			}
		}

		for _, batch := range view.Phase.Batches() {
			mesh := &meshes.Meshes[batch[0].ExtractedIndex]
			cache.Add(meshPipelineCacheKey{View: view.ViewId, Entity: mesh.EntityId}, pipelines.Specialize(configFor(mesh)))
		}

		// transparent batches are formed later, when the instances are written, so every
		// mesh item gets its pipeline. Neighbors often share the config.
		var prevConfigHash Hash
		var prevPipeline Pipeline

		for idx := range view.Transparent.Len() {
			item := view.Transparent.Get(idx)
			if _, isMesh := item.Type.(*meshRenderPhaseItem); !isMesh {
				continue
			}

			mesh := &meshes.Meshes[item.ExtractedIndex]

			config := configFor(mesh)
			if hash := config.Hash(); hash != prevConfigHash || idx == 0 {
				prevPipeline = pipelines.Specialize(config)
				prevConfigHash = hash
			}

			cache.Add(meshPipelineCacheKey{View: view.ViewId, Entity: mesh.EntityId}, prevPipeline)
		}
	}

	for view := range shadowViewsQuery.Items() {
		for _, batch := range view.Phase.Batches() {
			mesh := &meshes.Meshes[batch[0].ExtractedIndex]

			pipeline := pipelines.Specialize(shadowPipelineConfig{
				VertexLayout: mesh.Mesh.VertexLayout(),
				Skinned:      mesh.Skin.IsSet(),
				Morph:        mesh.HashMorphWeights,
			})

			cache.Add(meshPipelineCacheKey{View: view.ViewId, Entity: mesh.EntityId}, pipeline)
		}
	}
}

// meshInstances stores the instance buffer for all per-instance
// data of the meshes
type meshInstances struct {
	Buffer    *wgpu.Buffer
	Instances wgsl.InstanceWriter
}

func prepareMeshInstancesSystem(
	ctx *RenderContext,
	meshes *ExtractedMeshes,
	meshInstances *meshInstances,
	meshAllocator *MeshAllocator,
	morphUniforms *morphUniforms,
	materialUniforms *MaterialUniforms,
	viewsQuery byke.Query[struct {
		_           byke.With[Camera]
		Phase       *BinnedRenderPhase[Opaque]
		Transparent *SortableRenderPhase[Transparent]
	}],
	shadowPhases byke.Query[*BinnedRenderPhase[Shadow]],
) {
	instances := &meshInstances.Instances
	instances.Clear()

	appendInstance := func(item *ExtractedMesh) {
		bufs, ok := meshAllocator.Get(item.Mesh)
		if !ok {
			panic("mesh not found")
		}

		// write mesh instance data
		instances.StartNew(60)

		// transform
		instances.AppendVec3f(item.Transform.Column(0).Truncate())
		instances.AppendVec3f(item.Transform.Column(1).Truncate())
		instances.AppendVec3f(item.Transform.Column(2).Truncate())
		instances.AppendVec3f(item.Transform.Column(3).Truncate())

		// initial vertex position
		instances.AppendUint(bufs.FirstVertex)

		// material index
		instances.AppendUint(materialUniforms.Get(item.Material).Indices[item.EntityId])

		// reference morph info if available
		idx, _ := morphUniforms.DescriptorIndex(item.EntityId)
		instances.AppendUint(idx)
	}

	appendBatches := func(batches iter.Seq2[MeshKey, []RenderItem]) {
		for _, batch := range batches {
			if len(batch) == 0 {
				continue
			}

			batch[0].BatchBegin = uint32(instances.InstanceCount())
			batch[0].BatchCount = uint32(len(batch))

			for _, item := range batch {
				item := &meshes.Meshes[item.ExtractedIndex]
				appendInstance(item)
			}
		}
	}

	for phase := range shadowPhases.Items() {
		appendBatches(phase.Batches())
	}

	for view := range viewsQuery.Items() {
		appendBatches(view.Phase.Batches())

		// transparent phase needs explicit batching here

		var current *RenderItem
		var currentMesh *Mesh
		var currentLightmap *Texture
		var currentMaterialPipeline MaterialPipelineKey
		var currentMaterialBindGroup *MaterialBindGroupHandle

		for idx := range view.Transparent.Len() {
			item := view.Transparent.Get(idx)

			if _, isMesh := item.Type.(*meshRenderPhaseItem); !isMesh {
				// not a mesh, stop current batch
				current = nil
				continue
			}

			meshItem := &meshes.Meshes[item.ExtractedIndex]

			meshMaterialPipeline := meshItem.Material.BindGroup().PipelineKey
			meshMaterialBindGroup := meshItem.Material.BindGroup()
			if current == nil ||
				currentMesh != meshItem.Mesh ||
				currentLightmap != meshItem.Lightmap ||
				currentMaterialPipeline != meshMaterialPipeline ||
				currentMaterialBindGroup != meshMaterialBindGroup {

				// we begin a new batch here
				current = item
				currentMesh = meshItem.Mesh
				currentLightmap = meshItem.Lightmap
				currentMaterialPipeline = meshMaterialPipeline
				currentMaterialBindGroup = meshMaterialBindGroup

				// record begin of batch
				current.BatchBegin = uint32(instances.InstanceCount())
				current.BatchCount = 0
			}

			current.BatchCount += 1

			appendInstance(meshItem)
		}
	}

	// upload buffer to gpu
	instances.WriteTo(ctx, &meshInstances.Buffer, "Mesh Instances")
}

type MeshViewBindGroupLayoutOptions struct {
	EnvironmentMapLight bool

	// bind the spot light shadow maps
	Shadows bool
}

func (o MeshViewBindGroupLayoutOptions) Hash() Hash {
	h := HashFor[MeshViewBindGroupLayoutOptions]()
	h.Bool(o.EnvironmentMapLight)
	h.Bool(o.Shadows)
	return h
}

func MeshViewBindGroupLayout(opts MeshViewBindGroupLayoutOptions) wgpu.BindGroupLayoutDescriptor {
	var bindings = []wgpu.BindGroupLayoutEntry{
		// View, offset by active ViewUniforms
		Indexed(0, BindingLayoutBuffer(wgpu.BufferBindingTypeUniform, true)),

		// Globals
		Indexed(1, BindingLayoutBuffer(wgpu.BufferBindingTypeUniform, false)),

		// All the lights
		Indexed(10, BindingLayoutBuffer(wgpu.BufferBindingTypeUniform, false)),
		Indexed(11, BindingLayoutBuffer(wgpu.BufferBindingTypeReadOnlyStorage, false)),
		Indexed(12, BindingLayoutBuffer(wgpu.BufferBindingTypeReadOnlyStorage, false)),
		Indexed(13, BindingLayoutBuffer(wgpu.BufferBindingTypeReadOnlyStorage, false)),

		// shadow cascades of the directional lights
		Indexed(17, BindingLayoutBuffer(wgpu.BufferBindingTypeReadOnlyStorage, false)),

		// All morph descriptors
		Indexed(20, BindingLayoutBuffer(wgpu.BufferBindingTypeReadOnlyStorage, false)),

		// All morph weights
		Indexed(21, BindingLayoutBuffer(wgpu.BufferBindingTypeReadOnlyStorage, false)),

		// All skin joint transforms, offset by entityId
		Indexed(30, BindingLayoutBuffer(wgpu.BufferBindingTypeUniform, true)),
	}

	if opts.Shadows {
		bindings = append(bindings,
			// spot light shadow maps
			Indexed(14, wgpu.BindGroupLayoutEntry{
				Visibility: wgpu.ShaderStageFragment,
				Texture: wgpu.TextureBindingLayout{
					SampleType:    wgpu.TextureSampleTypeDepth,
					ViewDimension: wgpu.TextureViewDimension2DArray,
				},
			}),
			Indexed(15, BindingLayoutSampler(wgpu.SamplerBindingTypeComparison)),

			// point light shadow maps
			Indexed(16, wgpu.BindGroupLayoutEntry{
				Visibility: wgpu.ShaderStageFragment,
				Texture: wgpu.TextureBindingLayout{
					SampleType:    wgpu.TextureSampleTypeDepth,
					ViewDimension: wgpu.TextureViewDimensionCubeArray,
				},
			}),
		)
	}

	if opts.EnvironmentMapLight {
		bindings = append(bindings,
			// For PBR rendering, we might need the environment map & specular lighting
			// as well as its configuration parameters. If we do not have an environment map,
			// we'll bind an empty texture
			Indexed(40, BindingLayoutBuffer(wgpu.BufferBindingTypeUniform, true)),
			Indexed(41, BindingLayoutTextureCube(wgpu.TextureSampleTypeFloat, false)),
			Indexed(42, BindingLayoutTextureCube(wgpu.TextureSampleTypeFloat, false)),
			Indexed(43, BindingLayoutTexture2D(wgpu.TextureSampleTypeFloat, false)),
			Indexed(44, BindingLayoutSampler(wgpu.SamplerBindingTypeFiltering)),
		)
	}

	return SequentialLayoutWithLabel("MeshView", bindings...)
}

type MeshViewBindGroup struct {
	byke.Component[MeshViewBindGroup]
	Options   MeshViewBindGroupLayoutOptions
	BindGroup *wgpu.BindGroup
}

// prepareMeshViewBindGroupSystem prepares the "view" bind group for the mesh pipeline.
// It contains references to the projection, lights, etc.
// This is created once per view.
func prepareMeshViewBindGroupSystem(
	commands *byke.Commands,
	ctx *RenderContext,
	viewBindGroup ViewBindGroup,
	morphUniforms morphUniforms,
	skinUniforms skinUniforms,
	lights *lightsStorage,
	viewUniforms *ComponentUniforms[ViewUniforms],
	environments *ComponentUniforms[EnvironmentMapLight],
	brdfLookupTable brdfLookupTable,
	shadowMaps *shadowMaps,
	cameraQuery byke.Query[struct {
		_                   byke.With[ViewUniforms]
		EntityId            byke.EntityId
		EnvironmentMapLight byke.Option[EnvironmentMapLight]
		BindGroup           byke.OptionMut[MeshViewBindGroup]
		IsShadowView        byke.Has[ShadowView]
	}],
) {
	for camera := range cameraQuery.Items() {
		var opts MeshViewBindGroupLayoutOptions

		entries := []wgpu.BindGroupEntry{
			Indexed(0, viewUniforms.Binding()),
			Indexed(1, BindingBuffer(viewBindGroup.BufferGlobals)),

			Indexed(10, BindingBuffer(lights.BufConfig)),
			Indexed(11, BindingBuffer(lights.BufDirectionalLights)),
			Indexed(12, BindingBuffer(lights.BufPointLights)),
			Indexed(13, BindingBuffer(lights.BufSpotLights)),
			Indexed(17, BindingBuffer(lights.BufShadowCascades)),

			Indexed(20, BindingBuffer(morphUniforms.BufDescriptors)),
			Indexed(21, BindingBuffer(morphUniforms.BufWeights)),

			Indexed(30, BindingBufferSize(skinUniforms.BufJoints, 0, 64*256)),
		}

		// a shadow view must not bind the shadow maps it renders into:
		// wgpu rejects a texture used as attachment and binding in the same pass
		if !camera.IsShadowView.Exists() {
			opts.Shadows = true

			entries = append(entries,
				Indexed(14, BindingTextureView(shadowMaps.Map2d.SampleView)),
				Indexed(15, BindingSampler(shadowMaps.Sampler)),
				Indexed(16, BindingTextureView(shadowMaps.Point.SampleView)),
			)
		}

		if env, ok := camera.EnvironmentMapLight.Get(); ok {
			opts.EnvironmentMapLight = true

			entries = append(entries,
				Indexed(40, environments.Binding()),
				Indexed(41, BindingTextureView(env.DiffuseMap.TextureView)),
				Indexed(42, BindingTextureView(env.SpecularMap.TextureView)),
				Indexed(43, BindingTextureView(brdfLookupTable.Texture.TextureView)),
				Indexed(44, BindingSampler(brdfLookupTable.Texture.Sampler)),
			)
		}

		layout := MeshViewBindGroupLayout(opts)

		bindGroup := MeshViewBindGroup{
			Options: opts,
			BindGroup: ctx.CreateBindGroup(&wgpu.BindGroupDescriptor{
				Label:   "MeshView",
				Layout:  ctx.CreateBindGroupLayout(layout),
				Entries: Sequential(entries...),
			}),
		}

		if b, ok := camera.BindGroup.Get(); ok {
			// release previous bind group
			b.BindGroup.Release()

			// and replace with new one
			*b = bindGroup
		} else {
			commands.Entity(camera.EntityId).Insert(bindGroup)
		}
	}
}

type brdfLookupTable struct {
	Texture *Texture
}

//go:embed brdf-lut.ktx2
var brdfLookupTableTextureKTX []byte

func setupBrdfLookupTableSystem(commands *byke.Commands, ctx *RenderContext) {
	tex, err := LoadKTXToTexture(ctx,
		bytes.NewReader(brdfLookupTableTextureKTX),
		LoadKTXTextureOptions{},
		"brdf lut")

	if err != nil {
		panic(fmt.Errorf("load brdf-lut: %w", err))
	}

	commands.InsertResource(brdfLookupTable{Texture: tex})
}

// meshBindGroupKey holds everything that goes into a mesh bind group.
// Meshes without morph attributes and lightmap share one bind group.
type meshBindGroupKey struct {
	MorphAttributes *wgpu.Buffer
	Lightmap        *Texture
}

// MeshBindGroups holds the bind groups containing mesh
// specific data, such as the morph attribute data and the lightmap
type MeshBindGroups struct {
	groups       tickCache[meshBindGroupKey, *wgpu.BindGroup]
	emptyTexture *Texture
	emptyBuf     *wgpu.Buffer
}

func (m *MeshBindGroups) Get(buf MeshSlab, lightmap *Texture) (*wgpu.BindGroup, bool) {
	key := meshBindGroupKey{
		MorphAttributes: buf.MorphAttributes,
		Lightmap:        lightmap,
	}

	return m.groups.Get(key)
}

var MeshBindGroupLayout = SequentialLayoutWithLabel(
	"Mesh",
	// morph attributes
	BindingLayoutBuffer(wgpu.BufferBindingTypeReadOnlyStorage, false),

	// lightmap if available
	BindingLayoutTexture2D(wgpu.TextureSampleTypeFloat, false),
	BindingLayoutSampler(wgpu.SamplerBindingTypeFiltering),
)

func prepareMeshBindGroupSystem(
	ctx *RenderContext,
	bindGroups *MeshBindGroups,
	meshes *ExtractedMeshes,
	meshAllocator *MeshAllocator,
) {
	if bindGroups.emptyBuf == nil {
		bindGroups.emptyBuf = ctx.CreateBufferInit(&wgpu.BufferInitDescriptor{
			Label:    "empty",
			Contents: []byte{0, 0, 0, 0},
			Usage:    wgpu.BufferUsageStorage | wgpu.BufferUsageUniform,
		})

		bindGroups.emptyTexture = NewTexture2d(ctx, NewTexture2dOptions{
			Width:  1,
			Height: 1,
			Format: wgpu.TextureFormatRGBA8Unorm,
		})
	}

	// release bind groups not used in the previous frame,
	// e.g. of removed meshes or replaced morph buffers
	bindGroups.groups.Tick()

	for _, mesh := range meshes.Meshes {
		buf, ok := meshAllocator.Get(mesh.Mesh)
		if !ok {
			continue
		}

		if _, ok := bindGroups.Get(buf, mesh.Lightmap); ok {
			continue
		}

		var bindings []wgpu.BindGroupEntry

		if buf.MorphAttributes != nil {
			bindings = append(bindings,
				Indexed(0, BindingBuffer(buf.MorphAttributes)),
			)
		} else {
			bindings = append(bindings,
				Indexed(0, BindingBuffer(bindGroups.emptyBuf)),
			)
		}

		if lm := mesh.Lightmap; lm != nil {
			bindings = append(bindings,
				Indexed(1, BindingTextureView(lm.TextureView)),
				Indexed(2, BindingSampler(lm.Sampler)),
			)
		} else {
			bindings = append(bindings,
				Indexed(1, BindingTextureView(bindGroups.emptyTexture.TextureView)),
				Indexed(2, BindingSampler(bindGroups.emptyTexture.Sampler)),
			)
		}

		// create and cache new bind group for this combination
		key := meshBindGroupKey{MorphAttributes: buf.MorphAttributes, Lightmap: mesh.Lightmap}
		bindGroups.groups.Add(key, ctx.CreateBindGroup(&wgpu.BindGroupDescriptor{
			Label:   "Mesh",
			Layout:  ctx.CreateBindGroupLayout(MeshBindGroupLayout),
			Entries: Sequential(bindings...),
		}))
	}
}

var drawMeshesBatchSystemCached = byke.AsCachedSystem(drawMeshesBatchSystem)

func drawMeshesBatch(world *byke.World, pass *TrackedRenderPassEncoder, item RenderItem) (ok bool) {
	world.RunSystemWithInValue(drawMeshesBatchSystemCached, RenderTask{
		Pass: pass,
		Item: item,
	})

	return true
}

func drawMeshesBatchSystem(
	task byke.In[RenderTask],
	meshBindGroups MeshBindGroups,
	meshes *ExtractedMeshes,
	meshInstances *meshInstances,
	meshAllocator *MeshAllocator,
	meshPipelineCache *meshPipelineCache,
	materialBindGroups *MaterialBindGroups,
	skinUniforms *skinUniforms,
	viewQuery ViewQuery[struct {
		ViewId              byke.EntityId
		MeshBindGroup       *MeshViewBindGroup
		ViewUniformsOffset  DynamicOffset[ViewUniforms]
		EnvironmentMapLight byke.Option[DynamicOffset[EnvironmentMapLight]]
		ShadowView          byke.Has[ShadowView]
	}],
) {
	view := viewQuery.Get()

	pass := task.Value.Pass
	item := task.Value.Item

	mesh := meshes.Meshes[item.ExtractedIndex]

	buf, ok := meshAllocator.Get(mesh.Mesh)
	if !ok {
		// mesh not in cache, broken?
		panic("mesh data not in cache")
	}

	skinOffset, _ := skinUniforms.OffsetOf(mesh.Skin.EntityId)

	pipeline, ok := meshPipelineCache.Get(meshPipelineCacheKey{
		View:   view.ViewId,
		Entity: mesh.EntityId,
	})
	if !ok {
		panic("mesh pipeline not found")
	}

	meshBindGroup, ok := meshBindGroups.Get(buf, mesh.Lightmap)
	if !ok {
		panic("mesh bind group is missing")
	}

	dynamicOffsetsForViewGroup := []uint32{
		view.ViewUniformsOffset.Offset,
		skinOffset,
	}

	if off, ok := view.EnvironmentMapLight.Get(); ok {
		dynamicOffsetsForViewGroup = append(dynamicOffsetsForViewGroup, off.Offset)
	}

	pass.SetPipeline(pipeline.Get())

	if !view.MeshBindGroup.BindGroup.IsValid() {
		panic("invalid")
	}

	pass.SetBindGroup(0, view.MeshBindGroup.BindGroup, dynamicOffsetsForViewGroup)
	pass.SetBindGroup(1, meshBindGroup, nil)

	// the shadow pipeline has no material group. Meshes culled from all cameras have no material bind group.
	if !view.ShadowView.Exists() {
		pass.SetBindGroup(2, materialBindGroups.MustLookup(mesh.Material), nil)
	}

	// per instance data, like transformation, indices in global buffers, etc
	pass.SetVertexBuffer(0, meshInstances.Buffer, 0, wgpu.WholeSize)

	// the per vertex data for the current mesh
	pass.SetVertexBuffer(1, buf.Vertices, 0, wgpu.WholeSize)

	pass.SetIndexBuffer(buf.Indices, buf.IndexFormat, 0, wgpu.WholeSize)

	pass.DrawIndexed(buf.IndicesCount, item.BatchCount, buf.FirstIndex, int32(buf.FirstVertex), item.BatchBegin)
}
