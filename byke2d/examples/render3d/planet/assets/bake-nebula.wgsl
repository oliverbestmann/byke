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

// normal of the plane with most of the gas and stars
const PLANE: vec3f = vec3f(0.36, 0.86, -0.36);

// Marches through glowing gas and dark dust.
// rgb is the light of the nebula, a is the density of small stars
@fragment
fn nebula(in: noise::CubeVertex) -> @location(0) vec4f {
    let direction = noise::cube_direction(in.face, in.uv);

    let above_plane = dot(direction, normalize(PLANE));
    let warp = noise::fbm3(direction * 1.7 + vec3f(4.0, 1.0, 7.0), 4, 0.5);
    let band = exp(-pow((above_plane + 0.16 * warp.x) / 0.30, 2.0));

    var light = vec3f(0.0);
    var throughput = vec3f(1.0);

    const steps = 40;
    for (var i = 0; i < steps; i++) {
        let t = 1.1 + 0.9 * (f32(i) + 0.5) / f32(steps);
        let p = direction * t + warp * 0.35;

        let shape = noise::fbm(p * 1.55 + vec3f(3.0, 1.0, 2.0), 7, 0.55);
        let curl = noise::fbm3(p * 3.5 + vec3f(2.0, 6.0, 5.0), 4, 0.5);
        let filaments = 1.0 - abs(noise::fbm(p * 3.1 + 0.55 * curl + vec3f(8.0, 4.0, 1.0), 8, 0.60)) * 3.0;
        let dust_noise = noise::fbm(p * 2.4 + 0.40 * curl + vec3f(1.0, 13.0, 5.0), 9, 0.60);

        let gas = smoothstep(0.02, 0.75, shape + 0.28 * filaments + 0.52 * band - 0.42);
        let dust = smoothstep(0.10, 0.45, dust_noise + band * 0.30 - 0.12);

        // hydrogen glows red, oxygen teal, dust reflects blue
        let hue = noise::fbm(p * 0.9 + vec3f(7.0, 7.0, 3.0), 4, 0.5);
        var color = mix(vec3f(0.10, 0.20, 0.62), vec3f(0.72, 0.13, 0.30), smoothstep(-0.25, 0.35, hue));
        color = mix(color, vec3f(0.06, 0.48, 0.52), smoothstep(0.15, 0.55, -hue + 0.25 * filaments));
        color = mix(color, vec3f(1.0, 0.58, 0.34), smoothstep(0.55, 1.0, gas) * 0.55);

        let emission = color * (gas * gas * 2.2 + pow(saturate(filaments), 5.0) * gas * 2.6);

        light += throughput * emission / f32(steps);
        throughput *= exp(-(vec3f(1.2, 1.7, 2.4) * dust * 5.5 + gas * 0.8) / f32(steps));
    }

    // unresolved stars in the band
    let milky_way = band * (0.55 + 0.6 * noise::fbm(direction * 5.0, 7, 0.6));
    light += throughput * vec3f(0.10, 0.085, 0.075) * max(milky_way, 0.0);

    let stars = saturate((0.16 + 0.95 * band) * throughput.g);
    return vec4f(max(light, vec3f(0.0)), stars);
}
