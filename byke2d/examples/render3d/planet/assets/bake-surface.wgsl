import package::byke::fullscreen;
import package::planet::noise;
import package::planet::atmosphere;

@group(0) @binding(0) var height_map: texture_cube<f32>;
@group(0) @binding(1) var height_sampler: sampler;

@vertex
fn fullscreen_vertex_shader(
    @builtin(vertex_index) vertex_index: u32,
    @builtin(instance_index) face: u32,
) -> noise::CubeVertex {
    let out = fullscreen::vertex(vertex_index);
    return noise::CubeVertex(out.position, out.uv, face);
}

// Mountains with eroded slopes: octaves on steep ground count less, so ridges
// stay detailed and valleys get smooth.
fn eroded_mountains(p: vec3f) -> f32 {
    var q = p;
    var sum = 0.0;
    var amplitude = 1.0;
    var slope = vec3f(0.0);

    for (var i = 0; i < 9; i++) {
        let n = noise::noise_d(q);
        let ridge = 1.0 - abs(n.x) * 1.7;
        slope += n.yzw * -sign(n.x) * amplitude * 0.55;
        sum += amplitude * ridge * ridge / (1.0 + dot(slope, slope));

        amplitude *= 0.52;
        q = noise::rotate_octave(q) * 2.03;
        slope = noise::rotate_octave(slope);
    }

    return sum;
}

// height above the sea, land goes up to about 1, the sea floor down to about -1
fn terrain(p: vec3f) -> f32 {
    let warp = noise::fbm3(p * 1.4 + vec3f(3.1, 7.7, 1.3), 5, 0.5);
    let q = p + 0.32 * warp;

    // large plates and a coast with bays and islands
    var continent = noise::fbm(q * 1.05 + vec3f(12.4, 3.9, 8.2), 12, 0.53);
    continent += 0.28 * noise::fbm(p * 5.0 + warp * 1.5, 9, 0.56) * smoothstep(-0.35, 0.1, continent);
    continent -= 0.10;

    let land = smoothstep(-0.02, 0.22, continent);

    // long mountain ranges along the lines where a noise is zero
    let ranges_noise = noise::fbm(q * 1.25 + vec3f(-7.7, 21.3, 2.9), 4, 0.45);
    let ranges = exp(-ranges_noise * ranges_noise * 90.0);
    let highlands = smoothstep(0.1, 0.55, noise::fbm(q * 2.3 + vec3f(5.0, -3.0, 9.0), 4, 0.5));

    let rough = eroded_mountains(p * 7.0 + warp * 1.2);
    let hills = noise::fbm(p * 16.0 + warp, 9, 0.55);

    var height = continent * 0.35;
    height += land * (ranges * 0.62 + highlands * 0.22 + 0.03) * rough * 0.75;
    height += land * hills * 0.035;

    return height;
}

@fragment
fn height(in: noise::CubeVertex) -> @location(0) vec4f {
    return vec4f(terrain(noise::cube_direction(in.face, in.uv)), 0.0, 0.0, 1.0);
}

fn height_at(p: vec3f) -> f32 {
    return textureSampleLevel(height_map, height_sampler, p, 0.0).r;
}

fn land_height(p: vec3f) -> f32 {
    return max(height_at(p), 0.0);
}

// height of the terrain in units of the radius, exaggerated
const HEIGHT_SCALE: f32 = 0.026;

struct Surface {
    // rgb is the diffuse color, a is 1 on water
    @location(0) color: vec4f,
    // r: square root of the direct sun light on the ground, b: square root of the city lights
    // g: ambient occlusion on land and wind on water
    @location(1) light: vec4f,
}

@fragment
fn surface(in: noise::CubeVertex) -> Surface {
    let p = noise::cube_direction(in.face, in.uv);

    let tangent = normalize(cross(p, select(vec3f(0.0, 1.0, 0.0), vec3f(1.0, 0.0, 0.0), abs(p.y) > 0.9)));
    let bitangent = cross(p, tangent);

    let h = height_at(p);
    let texel = 2.0 / f32(textureDimensions(height_map).x);

    let slope_x = land_height(p + tangent * texel) - land_height(p - tangent * texel);
    let slope_y = land_height(p + bitangent * texel) - land_height(p - bitangent * texel);
    let gradient = (tangent * slope_x + bitangent * slope_y) * HEIGHT_SCALE / (2.0 * texel);
    let normal = normalize(p - gradient);
    let steepness = length(gradient);

    // compare with the height around to find valleys and ridges
    var occlusion = 0.0;
    var curvature = 0.0;
    for (var i = 0; i < 16; i++) {
        let angle = f32(i) * 2.39996;
        let radius = texel * (1.5 + f32(i) * 0.9);
        let around = land_height(p + (tangent * cos(angle) + bitangent * sin(angle)) * radius);
        let rise = (around - max(h, 0.0)) * HEIGHT_SCALE / radius;
        occlusion += clamp(rise, 0.0, 1.0);
        curvature += clamp(rise, -1.0, 1.0);
    }
    let ambient = clamp(1.0 - occlusion / 16.0 * 1.6, 0.0, 1.0);
    curvature /= 16.0;

    let latitude = abs(p.y);
    let detail = noise::fbm(p * 40.0, 7, 0.6);
    let broad = noise::fbm(p * 3.5 + vec3f(9.1, 2.2, -4.0), 7, 0.55);

    // colder towards the poles and on mountains
    let temperature = 1.08 - 1.15 * pow(latitude, 1.7) - max(h, 0.0) * 0.95 + broad * 0.10 + detail * 0.03;

    // wet at the equator and in the middle latitudes, dry around 25 degrees like the Sahara
    let dry_belt = exp(-pow((latitude - 0.40) / 0.17, 2.0));
    var moisture = 0.60 - 0.52 * dry_belt + 0.55 * broad + 0.10 * detail;
    moisture += smoothstep(0.10, 0.0, h) * 0.22;
    moisture += clamp(curvature * 2.0, -0.15, 0.25);

    // colors by climate, linear and roughly as dark as seen from orbit
    let sand = mix(vec3f(0.42, 0.27, 0.14), vec3f(0.50, 0.38, 0.24), smoothstep(-0.4, 0.5, noise::fbm(p * 9.0, 6, 0.6)));
    let savanna = vec3f(0.23, 0.18, 0.070);
    let grass = vec3f(0.085, 0.125, 0.032);
    let forest = vec3f(0.026, 0.062, 0.016);
    let taiga = vec3f(0.032, 0.048, 0.026);
    let tundra = vec3f(0.135, 0.115, 0.080);
    let rock = mix(vec3f(0.15, 0.125, 0.10), vec3f(0.23, 0.18, 0.14), smoothstep(0.7, 0.3, moisture));

    var color = mix(sand, savanna, smoothstep(0.18, 0.36, moisture));
    color = mix(color, grass, smoothstep(0.33, 0.50, moisture));
    color = mix(color, mix(taiga, forest, smoothstep(0.45, 0.75, temperature)), smoothstep(0.46, 0.66, moisture));
    color = mix(tundra, color, smoothstep(0.20, 0.36, temperature));
    color = mix(color, rock, smoothstep(0.28, 0.60, steepness) * 0.8);
    color = mix(color, rock * 1.1, smoothstep(0.30, 0.55, h) * 0.7);
    color *= 1.0 + 0.45 * detail + 0.25 * noise::fbm(p * 160.0, 4, 0.6);

    // snow does not stick to steep slopes
    let snow_line = temperature + steepness * 0.10 + detail * 0.05;
    let snow = smoothstep(0.20, 0.10, snow_line);
    color = mix(color, vec3f(0.80, 0.84, 0.88), snow);

    // Water: turquoise on the shelf, dark blue in the deep. Darker than land, most
    // light comes back from the reflection.
    let depth = max(-h, 0.0);
    let warm = smoothstep(0.35, 0.75, temperature);
    let shallow = mix(vec3f(0.018, 0.070, 0.075), vec3f(0.035, 0.190, 0.185), warm);
    var sea = mix(shallow, vec3f(0.007, 0.040, 0.075), smoothstep(0.0, 0.035, depth));
    sea = mix(sea, vec3f(0.0025, 0.012, 0.035), smoothstep(0.02, 0.13, depth));
    // plankton
    sea += vec3f(0.0, 0.008, 0.003) * smoothstep(0.1, 0.8, noise::fbm(p * 7.0 + 0.8 * noise::fbm3(p * 5.0, 5, 0.6), 7, 0.6));

    // sea ice with cracks
    let cells = noise::cellular(p * 45.0 + 0.4 * noise::fbm3(p * 30.0, 3, 0.5));
    let cracks = smoothstep(0.0, 0.09, cells.y - cells.x);
    let ice_edge = temperature + 0.10 * detail;
    let ice = smoothstep(0.17, 0.09, ice_edge) * mix(cracks, 1.0, smoothstep(0.10, -0.05, ice_edge));
    sea = mix(sea, vec3f(0.62, 0.70, 0.76), ice);

    let coast = smoothstep(0.0012, -0.0012, h);
    color = mix(color, sea, coast);
    let water = coast * (1.0 - ice);

    // march towards the sun through the terrain
    let sun = atmosphere::SUN;
    let start = 1.0 + max(h, 0.0) * HEIGHT_SCALE + 0.0001;
    var visible = 1.0;
    for (var i = 1; i <= 40; i++) {
        let t = 0.07 * pow(f32(i) / 40.0, 1.7);
        let q = p * start + sun * t;
        let r = length(q);
        let above = r - 1.0 - land_height(q / r) * HEIGHT_SCALE;
        visible = min(visible, smoothstep(-0.03, 0.03, above / t));
    }

    // the sea is lit in planet.wgsl
    let direct = max(dot(normal, sun), 0.0) * visible;

    // wind patterns on the water
    let wind = noise::fbm(p * 5.0 + 1.2 * noise::fbm3(p * 3.0, 5, 0.55), 9, 0.58);
    let ambient_or_wind = mix(ambient, saturate(wind * 0.5 + 0.5), coast);

    return Surface(
        vec4f(max(color, vec3f(0.0)), water),
        vec4f(sqrt(direct), ambient_or_wind, sqrt(city_lights(p, h, temperature, moisture) * (1.0 - coast)), 1.0),
    );
}

fn city_lights(p: vec3f, h: f32, temperature: f32, moisture: f32) -> f32 {
    // where people live: mild, not too dry, low and close to the coast
    var habitable = smoothstep(0.30, 0.50, temperature) * smoothstep(0.12, 0.40, moisture) * smoothstep(0.30, 0.08, h);
    habitable *= 0.35 + 0.65 * smoothstep(0.09, 0.01, h);
    // some countries have more cities than others
    habitable *= smoothstep(-0.45, 0.15, noise::fbm(p * 3.2 + vec3f(4.0, 8.0, 15.0), 4, 0.5));

    if habitable <= 0.0 {
        return 0.0;
    }

    let warped = p + 0.004 * noise::fbm3(p * 60.0, 3, 0.5);
    var light = 0.0;

    // big cities, towns and villages
    var scale = 26.0;
    for (var i = 0; i < 4; i++) {
        let cell = noise::cellular(warped * scale);
        let exists = step(1.0 - habitable, cell.z);
        light += exists * exp(-cell.x * cell.x * 90.0) * (0.45 + cell.z);
        // roads between them
        light += habitable * 0.10 * smoothstep(0.045, 0.0, cell.y - cell.x) * smoothstep(0.35, 0.8, habitable);
        scale *= 2.1;
    }

    // break up the smooth blobs into streets
    let streets = 0.35 + 1.1 * pow(saturate(noise::fbm(p * 420.0, 2, 0.6) * 0.8 + 0.5), 2.0);
    return saturate(light * streets);
}
