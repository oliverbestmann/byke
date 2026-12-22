import package::byke::fullscreen;
import package::planet::noise;

@vertex
fn fullscreen_vertex_shader(
    @builtin(vertex_index) vertex_index: u32,
    @builtin(instance_index) face: u32,
) -> noise::CubeVertex {
    let out = fullscreen::vertex(vertex_index);
    return noise::CubeVertex(out.position, out.uv, face);
}

struct Cyclone {
    center: vec3f,
    radius: f32,
    // turns of the spiral, negative on the southern half
    spin: f32,
    // 1 for a tropical storm with an eye
    eye: f32,
}

const CYCLONES = array<Cyclone, 7>(
    Cyclone(vec3f(0.60, 0.36, 0.71), 0.11, 3.6, 1.0),
    Cyclone(vec3f(-0.82, -0.34, 0.45), 0.10, -3.4, 1.0),
    Cyclone(vec3f(0.05, 0.72, 0.69), 0.26, 2.3, 0.0),
    Cyclone(vec3f(0.78, -0.62, 0.10), 0.28, -2.2, 0.0),
    Cyclone(vec3f(-0.60, 0.70, 0.39), 0.24, 2.0, 0.0),
    Cyclone(vec3f(0.55, 0.72, -0.42), 0.28, 2.2, 0.0),
    Cyclone(vec3f(0.10, -0.75, -0.65), 0.30, -2.4, 0.0),
);

fn rotate(p: vec3f, axis: vec3f, angle: f32) -> vec3f {
    let c = cos(angle);
    return p * c + cross(axis, p) * sin(angle) + axis * dot(axis, p) * (1.0 - c);
}

// Cloud cover by thickness.
// r: thick clouds, g: thin high clouds
@fragment
fn clouds(in: noise::CubeVertex) -> @location(0) vec4f {
    let p = noise::cube_direction(in.face, in.uv);

    // wind up the air around the cyclones
    var q = p;
    var storm = 0.0;
    var eye = 0.0;
    for (var i = 0; i < 7; i++) {
        var cyclone = CYCLONES[i];
        let center = normalize(cyclone.center);
        let dist = distance(p, center) / cyclone.radius;
        if dist > 3.0 {
            continue;
        }

        let falloff = exp(-dist * dist * 1.1);
        q = rotate(q, center, cyclone.spin * falloff);

        // spiral arms, they open towards the outside
        let tangent = normalize(cross(center, vec3f(0.0, 1.0, 0.0)));
        let bitangent = cross(center, tangent);
        let local = vec2f(dot(p, tangent), dot(p, bitangent));
        let angle = atan2(local.y, local.x);
        let wobble = noise::fbm(p * 11.0, 6, 0.55);
        let arms = 0.5 + 0.5 * cos(2.0 * angle + sign(cyclone.spin) * 5.5 * log(dist + 0.15) + 1.8 * wobble);

        // tropical storms are a closed disc of clouds, the others are loose arms
        let disc = smoothstep(1.15, 0.35, dist + 0.25 * wobble);
        storm += mix(falloff * (arms * 0.75 - 0.30), disc * (0.75 + 0.35 * arms) + falloff * arms * 0.45, cyclone.eye);
        eye = max(eye, cyclone.eye * smoothstep(0.13, 0.05, dist + 0.02 * wobble));
    }

    // Follow the wind backwards. This stretches the noise below into streaks and swirls.
    var r = q;
    for (var i = 0; i < 14; i++) {
        let big = noise::noise_d(r * 2.6 + vec3f(1.0, 5.0, 9.0));
        let small = noise::noise_d(r * 7.0 + vec3f(8.0, 2.0, 4.0));
        let tiny = noise::noise_d(r * 19.0 + vec3f(3.0, 6.0, 1.0));
        let potential = big.yzw + small.yzw * 0.40 + tiny.yzw * 0.13;
        var wind = cross(r, potential) * 0.0125;
        // trade winds blow west, west winds blow east
        wind += cross(vec3f(0.0, 1.0, 0.0), r) * 0.010 * cos(r.y * 4.5);
        r = normalize(r - wind);
    }

    let latitude = p.y + 0.10 * noise::fbm(p * 2.2, 3, 0.5);

    // rain belts at the equator and in the middle latitudes
    let equator = exp(-pow(latitude / 0.12, 2.0));
    let west_winds = exp(-pow((abs(latitude) - 0.72) / 0.22, 2.0));
    let dry = exp(-pow((abs(latitude) - 0.36) / 0.13, 2.0));

    let weather = noise::fbm(r * 2.1 + vec3f(2.7, 9.2, 4.4), 6, 0.55);
    let streaks = noise::fbm(r * vec3f(4.0, 6.5, 4.0) + vec3f(6.0, 1.0, 3.0), 9, 0.60);

    // the small structures only follow the wind a bit, they are too young to be streaks
    let young = mix(q, r, 0.35);
    let puffy = noise::fbm3(young * 24.0, 5, 0.58);
    let cells = 1.0 - noise::cellular(young * 60.0 + 1.3 * puffy).x;
    let small_cells = 1.0 - noise::cellular(young * 170.0 + 2.6 * puffy).x;
    let billows = noise::fbm(young * 30.0 + 0.7 * puffy, 7, 0.64);

    var cover = weather * 0.95 + streaks * 0.62 - 0.14;
    cover += equator * 0.16 + west_winds * 0.20 - dry * 0.26;
    cover += storm * 0.62;

    // The threshold is wide, so clouds have thin edges and thick centers.
    let detail = billows * 0.34 + (cells - 0.5) * 0.24 + (small_cells - 0.5) * 0.16;
    var thick = smoothstep(-0.04, 1.15, cover + detail * (0.75 + 0.5 * streaks));

    // fields of fair weather clouds over the sea
    let fields = smoothstep(-0.10, 0.50, noise::fbm(r * 3.4 + vec3f(1.0, 4.0, 2.0), 6, 0.58) - max(cover, 0.0) * 1.5);
    let puffs = smoothstep(0.50, 1.10, cells * 0.45 + small_cells * 0.55 + billows * 0.45 + fields * 0.25);
    thick = max(thick, fields * puffs * 0.42);

    thick *= 1.0 - eye;

    // cirrus, long thin veils
    let veil = noise::fbm(r * vec3f(7.0, 12.0, 7.0) + vec3f(14.0, 3.0, 8.0), 9, 0.66);
    let thin = smoothstep(-0.05, 1.0, veil + weather * 0.45 + storm * 0.25 - 0.05) * (1.0 - eye);

    return vec4f(saturate(thick), saturate(thin), 0.0, 1.0);
}
