// Noise functions shared by the bake shaders.

// a corner of the fullscreen triangle that bakes one face of a cube map
struct CubeVertex {
    @builtin(position) position: vec4f,
    @location(0) uv: vec2f,
    @location(1) @interpolate(flat) face: u32,
}

const PI: f32 = 3.14159265359;

// direction of a texel of a cube map face, uv goes from the top left (0, 0) to (1, 1)
fn cube_direction(face: u32, uv: vec2f) -> vec3f {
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

// pcg3d, http://www.jcgt.org/published/0009/03/02/
fn hash_u(cell: vec3i) -> vec3u {
    var v = bitcast<vec3u>(cell) * 1664525u + 1013904223u;
    v.x += v.y * v.z;
    v.y += v.z * v.x;
    v.z += v.x * v.y;
    v ^= v >> vec3u(16u);
    v.x += v.y * v.z;
    v.y += v.z * v.x;
    v.z += v.x * v.y;
    return v;
}

// three random values in 0..1
fn hash3(cell: vec3i) -> vec3f {
    return vec3f(hash_u(cell) >> vec3u(8u)) * (1.0 / 16777216.0);
}

fn gradient(cell: vec3i) -> vec3f {
    return hash3(cell) * 2.0 - 1.0;
}

// gradient noise in about -1..1, the derivative is in yzw
fn noise_d(p: vec3f) -> vec4f {
    let i = vec3i(floor(p));
    let f = fract(p);

    let u = f * f * f * (f * (f * 6.0 - 15.0) + 10.0);
    let du = 30.0 * f * f * (f * (f - 2.0) + 1.0);

    let ga = gradient(i);
    let gb = gradient(i + vec3i(1, 0, 0));
    let gc = gradient(i + vec3i(0, 1, 0));
    let gd = gradient(i + vec3i(1, 1, 0));
    let ge = gradient(i + vec3i(0, 0, 1));
    let gf = gradient(i + vec3i(1, 0, 1));
    let gg = gradient(i + vec3i(0, 1, 1));
    let gh = gradient(i + vec3i(1, 1, 1));

    let va = dot(ga, f);
    let vb = dot(gb, f - vec3f(1.0, 0.0, 0.0));
    let vc = dot(gc, f - vec3f(0.0, 1.0, 0.0));
    let vd = dot(gd, f - vec3f(1.0, 1.0, 0.0));
    let ve = dot(ge, f - vec3f(0.0, 0.0, 1.0));
    let vf = dot(gf, f - vec3f(1.0, 0.0, 1.0));
    let vg = dot(gg, f - vec3f(0.0, 1.0, 1.0));
    let vh = dot(gh, f - vec3f(1.0, 1.0, 1.0));

    let k1 = vb - va;
    let k2 = vc - va;
    let k3 = ve - va;
    let k4 = va - vb - vc + vd;
    let k5 = va - vc - ve + vg;
    let k6 = va - vb - ve + vf;
    let k7 = -va + vb + vc - vd + ve - vf - vg + vh;

    let value = va + u.x * k1 + u.y * k2 + u.z * k3 + u.x * u.y * k4 + u.y * u.z * k5 + u.z * u.x * k6 + u.x * u.y * u.z * k7;

    let derivative = ga
        + u.x * (gb - ga) + u.y * (gc - ga) + u.z * (ge - ga)
        + u.x * u.y * (ga - gb - gc + gd) + u.y * u.z * (ga - gc - ge + gg) + u.z * u.x * (ga - gb - ge + gf)
        + u.x * u.y * u.z * (-ga + gb + gc - gd + ge - gf - gg + gh)
        + du * vec3f(
            k1 + u.y * k4 + u.z * k6 + u.y * u.z * k7,
            k2 + u.x * k4 + u.z * k5 + u.z * u.x * k7,
            k3 + u.y * k5 + u.x * k6 + u.x * u.y * k7,
        );

    return vec4f(value, derivative);
}

fn noise(p: vec3f) -> f32 {
    return noise_d(p).x;
}

fn fbm(p: vec3f, octaves: i32, gain: f32) -> f32 {
    var q = p;
    var sum = 0.0;
    var amplitude = 1.0;

    for (var i = 0; i < octaves; i++) {
        sum += amplitude * noise(q);
        amplitude *= gain;
        // rotate every octave to hide the grid
        q = rotate_octave(q) * 2.03;
    }

    return sum;
}

fn fbm3(p: vec3f, octaves: i32, gain: f32) -> vec3f {
    return vec3f(
        fbm(p, octaves, gain),
        fbm(p.yzx + vec3f(31.7, 11.3, 57.1), octaves, gain),
        fbm(p.zxy + vec3f(-17.9, 43.7, 23.3), octaves, gain),
    );
}

fn rotate_octave(p: vec3f) -> vec3f {
    return vec3f(
        dot(p, vec3f(0.00, 0.80, 0.60)),
        dot(p, vec3f(-0.80, 0.36, -0.48)),
        dot(p, vec3f(-0.60, -0.48, 0.64)),
    );
}

// distance to the closest and the second closest random point, and a random value of the closest cell
fn cellular(p: vec3f) -> vec3f {
    let base = vec3i(floor(p));
    let f = fract(p);

    var closest = vec3f(10.0, 10.0, 0.0);

    for (var z = -1; z <= 1; z++) {
        for (var y = -1; y <= 1; y++) {
            for (var x = -1; x <= 1; x++) {
                let offset = vec3i(x, y, z);
                let random = hash3(base + offset);
                let delta = vec3f(offset) + random - f;
                let dist = dot(delta, delta);

                if dist < closest.x {
                    closest = vec3f(dist, closest.x, fract(random.x * 17.0 + random.y * 5.0));
                } else if dist < closest.y {
                    closest.y = dist;
                }
            }
        }
    }

    return vec3f(sqrt(closest.xy), closest.z);
}
