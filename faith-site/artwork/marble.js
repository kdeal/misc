// Render twelve green marble and six honey marble beads once for the strand.
// Each sphere cuts through a different part of the stone in the same light.
function drawMarble() {
  const size = 176;
  const { canvas, ctx } = drawingSurface(6 * size, 3 * size, 1);
  const pixels = ctx.createImageData(canvas.width, canvas.height);
  const random = randomRange(71591);
  const field = Float32Array.from({length: 256 * 256}, () => random(-1, 1));
  const mix = (a, b, f) => a + (b - a) * f;
  const smooth = t => t * t * (3 - 2 * t);
  const clamp = t => Math.max(0, Math.min(t, 1));
  const at = (x, y) => field[(x & 255) + 256 * (y & 255)];

  function noise(x, y) {
    const i = Math.floor(x), j = Math.floor(y);
    const u = smooth(x - i), v = smooth(y - j);
    return mix(mix(at(i, j), at(i + 1, j), u), mix(at(i, j + 1), at(i + 1, j + 1), u), v);
  }

  function grain(x, y) {
    let n = 0, weight = .55;
    for (let i = 0; i < 7; i++) {
      n += weight * noise(x, y);
      [x, y] = [1.71 * x - 1.24 * y, 1.24 * x + 1.71 * y];
      weight *= .54;
    }
    return n;
  }

  const green = [[5, 37, 36], [94, 162, 135], [246, 245, 211]];
  const honey = [[105, 44, 10], [255, 189, 84], [255, 248, 212]];
  for (let tile = 0; tile < 18; tile++) {
    const [deep, pale, calcite] = tile < 12 ? green : honey;
    const angle = random(0, Math.PI);
    const sin = Math.sin(angle), cos = Math.cos(angle);
    const seed = random(0, 256);
    for (let j = 0; j < size; j++) {
      for (let i = 0; i < size; i++) {
        const x = (2 * i + 1 - size) / (size - 3);
        const y = (2 * j + 1 - size) / (size - 3);
        const r = Math.hypot(x, y);
        if (r > 1) continue;
        const z = Math.sqrt(1 - r * r);

        // Warp the strata at several scales, then pick out the narrow veins.
        const u = cos * x + sin * y + .32 * z + seed;
        const v = cos * y - sin * x + .53 * z;
        const fold = grain(u * 1.9, v * 1.9);
        const cloud = grain(u * 3, v * 4 + fold);
        const band = v + .54 * fold + .09 * cloud;
        const seam = Math.abs(Math.sin(band * 5.6 + seed));
        const fissure = Math.abs(grain(u * 2 + fold, v * 2 + 6));
        const mineral = clamp(.46 + .67 * cloud + .4 * fold + .15 * Math.sin(band * 16));
        const veins = clamp((.87 * Math.exp(-seam * 11) + .33 * Math.exp(-seam * 2.4)
          + .49 * Math.exp(-fissure * 54)) * (.84 + .85 * cloud));

        // Diffuse daylight, broad sky reflection, polished glint and rim light.
        const light = Math.max(0, -.48 * x - .63 * y + .61 * z);
        const diffuse = .39 + .76 * light + .15 * z;
        const sky = clamp(.15 - y) * .16;
        const edge = .32 * (1 - z) ** 3;
        const d = ((x + .37) * .8 + (y + .52) * .6) ** 2
          + 3 * ((y + .52) * .8 - (x + .37) * .6) ** 2;
        const shine = .89 * Math.exp(-d * 34) + .19 * Math.exp(-d * 6);
        const bounce = Math.exp(-((z - .37) ** 2) * 45) * clamp(y + .35 * x) * .16;
        const reflection = clamp(sky + edge + shine + bounce);
        const offset = 4 * ((Math.floor(tile / 6) * size + j) * canvas.width + (tile % 6) * size + i);
        for (let c = 0; c < 3; c++) {
          const stone = mix(mix(deep[c], pale[c], mineral), calcite[c], veins);
          pixels.data[offset + c] = mix(stone * diffuse, 255, reflection);
        }
        pixels.data[offset + 3] = 255 * clamp((1 - r) * size / 2);
      }
    }
  }
  ctx.putImageData(pixels, 0, 0);
  return canvas;
}
