import package::byke::fullscreen;
import package::byke::math;

// Filters one face of the reflection probe, see probe.go.

struct FaceVertex {
    @builtin(position)
    position: vec4f,
    @location(0)
    uv: vec2f,
    @location(1) @interpolate(flat)
    parameters: u32,
}

@vertex
fn fullscreen_vertex_shader(
    @builtin(vertex_index) vertex_index: u32,
    @builtin(instance_index) parameters: u32,
) -> FaceVertex {
    let out = fullscreen::vertex(vertex_index);
    return FaceVertex(out.position, out.uv, parameters);
}

@group(0) @binding(0)
var environment: texture_cube<f32>;
@group(0) @binding(1)
var environment_sampler: sampler;

fn face_direction(face: u32, uv: vec2f) -> vec3f {
    let p = uv * 2.0 - 1.0;
    switch face {
        case 0u: { return normalize(vec3f(1.0, -p.y, -p.x)); }
        case 1u: { return normalize(vec3f(-1.0, -p.y, p.x)); }
        case 2u: { return normalize(vec3f(p.x, 1.0, p.y)); }
        case 3u: { return normalize(vec3f(p.x, -1.0, -p.y)); }
        case 4u: { return normalize(vec3f(p.x, -p.y, 1.0)); }
        default: { return normalize(vec3f(-p.x, -p.y, -1.0)); }
    }
}

fn basis(n: vec3f) -> mat3x3f {
    let up = select(vec3f(0.0, 1.0, 0.0), vec3f(1.0, 0.0, 0.0), abs(n.y) > 0.9);
    let x = normalize(cross(up, n));
    return mat3x3f(x, cross(n, x), n);
}

fn hammersley(i: u32, count: u32) -> vec2f {
    return vec2f((f32(i) + 0.5) / f32(count), f32(reverseBits(i)) / 4294967296.0);
}

// mip level where one texel covers the solid angle of one sample
fn sample_level(pdf: f32, count: u32) -> f32 {
    let size = f32(textureDimensions(environment).x);
    let texel = 4.0 * math::PI / (6.0 * size * size);
    let solid_angle = 1.0 / (f32(count) * max(pdf, 0.0001));
    return max(0.0, 0.5 * log2(solid_angle / texel) + 0.8);
}

fn fetch(direction: vec3f, level: f32) -> vec3f {
    // a few very bright texels would flicker
    return min(textureSampleLevel(environment, environment_sampler, direction, level).rgb, vec3f(20.0));
}

@fragment
fn specular(in: FaceVertex) -> @location(0) vec4f {
    let n = face_direction(in.parameters & 15u, in.uv);
    let mip = (in.parameters >> 4u) & 15u;
    let blend = f32(in.parameters >> 8u) / 256.0;

    if mip == 0u {
        return vec4f(fetch(n, 0.0), blend);
    }

    // the mip level is the perceptual roughness
    let roughness = f32(mip) / 6.0;
    let a = roughness * roughness;
    let frame = basis(n);

    const count = 48u;
    var sum = vec3f(0.0);
    var weight = 0.0;

    for (var i = 0u; i < count; i++) {
        let xi = hammersley(i, count);
        let phi = 2.0 * math::PI * xi.x;
        let cos_h = sqrt((1.0 - xi.y) / (1.0 + (a * a - 1.0) * xi.y));
        let sin_h = sqrt(1.0 - cos_h * cos_h);
        let h = frame * vec3f(cos(phi) * sin_h, sin(phi) * sin_h, cos_h);
        let l = reflect(-n, h);

        let n_l = dot(n, l);
        if n_l <= 0.0 {
            continue;
        }

        let d = (cos_h * cos_h) * (a * a - 1.0) + 1.0;
        let pdf = a * a / (math::PI * d * d) / 4.0;
        sum += fetch(l, sample_level(pdf, count)) * n_l;
        weight += n_l;
    }

    return vec4f(sum / max(weight, 0.001), blend);
}

// the average incoming light, weighted by the cosine
@fragment
fn diffuse(in: FaceVertex) -> @location(0) vec4f {
    let n = face_direction(in.parameters & 15u, in.uv);
    let blend = f32(in.parameters >> 8u) / 256.0;
    let frame = basis(n);

    const count = 96u;
    var sum = vec3f(0.0);

    for (var i = 0u; i < count; i++) {
        let xi = hammersley(i, count);
        let phi = 2.0 * math::PI * xi.x;
        let r = sqrt(xi.y);
        let z = sqrt(1.0 - xi.y);
        let l = frame * vec3f(cos(phi) * r, sin(phi) * r, z);
        sum += fetch(l, sample_level(z / math::PI, count));
    }

    return vec4f(sum / f32(count), blend);
}
