// Use independent sequences for the sky and terrain so the same trees and
// ridgelines appear in both scenes, even when the number of stars changes.
function randomRange(seed) {
  return (low = 0, high = 1) => {
    seed = seed * 16807 % 2147483647;
    return low + (high - low) * (seed / 2147483647);
  };
}

function drawingSurface(width, height, scale) {
  const canvas = document.createElement("canvas");
  canvas.width = width * scale;
  canvas.height = height * scale;
  const ctx = canvas.getContext("2d");
  ctx.scale(scale, scale);

  function gradient(top, bottom, ...colors) {
    const fill = ctx.createLinearGradient(0, top, 0, bottom);
    colors.forEach((color, i) => fill.addColorStop(i / (colors.length - 1), color));
    return fill;
  }

  function oval(x, y, rx, ry, color) {
    ctx.fillStyle = color;
    ctx.beginPath();
    ctx.ellipse(x, y, rx, ry, 0, 0, Math.PI * 2);
    ctx.fill();
  }

  return { canvas, ctx, width, height, scale, gradient, oval };
}

function drawLandscape(portrait, colors, drawSky) {
  const surface = drawingSurface(portrait ? 650 : 1800, 640, portrait ? 2 : 1.8);
  const { canvas, ctx, width, gradient, oval } = surface;
  const center = width / 2;
  const random = randomRange(152492);

  function cloud(x, y, size) {
    ctx.save();
    ctx.translate(x, y);
    ctx.scale(size, size);
    ctx.fillStyle = colors.clouds[0];
    ctx.fill(new Path2D("M-220 0 Q-185 -5 -138 -5 Q-106 -15 -80 -13 C-45 -45 -14 -34 0 -20 Q24 -22 54 -8 Q78 -10 96 -5 Q141 -5 196 0Z"));
    oval(-60, 10, 100, 1.4, colors.clouds[1]);
    oval(102, 6, 62, 1, colors.clouds[1]);
    ctx.restore();
  }

  drawSky(surface, radius => {
    cloud(width * 0.057, 124, 1.17);
    cloud(width * 0.93, 86, 1.1);
    cloud(center * 0.64, 193, 0.56);
    cloud(center * 1.49, 183, 0.39);
    cloud(center + radius * 1.72, 223, 0.46);
    cloud(center - radius * 1.68, 247, 0.43);
  });

  function tree(x, y, height, color) {
    const spread = random(0.115, 0.24) * height;
    ctx.fillStyle = color;
    ctx.beginPath();
    ctx.moveTo(x, y - height);
    for (const side of [1, -1]) {
      const points = [];
      for (let i = 0.06; i < 0.94; i += random(0.028, 0.076)) {
        const length = spread * (0.07 + i * 0.93) * random(0.53, 1.12);
        const base = y - height * (1 - i);
        points.push([x + side * length * 0.25, base - 0.09 * height]);
        for (let k = 0; k <= 8; k++) {
          const u = k / 8;
          points.push([x + side * length * u, base + height * (0.1 * u - 0.04 + random(-0.05, 0.012))]);
          points.push([x + side * length * (u + random(0.015, 0.17)),
                       base + height * (0.1 * u - 0.025 + random(-0.014, 0.02))]);
        }
        points.push([x + side * length * 0.3, base + height * 0.026]);
      }
      points.push([x + side * 0.012 * height, y + 0.05 * height]);
      if (side === -1) points.reverse();
      for (const point of points) ctx.lineTo(...point);
    }
    ctx.fill();
  }

  // Ridge control points use fractions of the canvas width and fixed heights.
  function hill(points, color, roughness, treeHeight = 0, base = 660) {
    const ridge = [];
    const keys = points.map(([x, y]) => [x * width, y]);
    function subdivide(a, b) {
      const span = b[0] - a[0];
      if (span < 1.1) {
        ridge.push(a);
        return;
      }
      const fraction = random(0.36, 0.64);
      const offset = roughness * random(-1, 1) * Math.pow(span, 0.68);
      const mid = [a[0] + span * fraction, a[1] + (b[1] - a[1]) * fraction + offset];
      subdivide(a, mid);
      subdivide(mid, b);
    }
    for (let i = 1; i < keys.length; i++) subdivide(keys[i - 1], keys[i]);
    ridge.push(keys.at(-1));

    ctx.fillStyle = color;
    ctx.beginPath();
    ctx.moveTo(keys[0][0], base);
    for (const point of ridge) ctx.lineTo(...point);
    ctx.lineTo(keys.at(-1)[0], base);
    ctx.fill();

    if (!treeHeight) return;
    for (const [x, y] of ridge) {
      if (random() < Math.min(0.95, 10 / treeHeight)) {
        tree(x, y + treeHeight * 0.15, treeHeight * random(0.24, 1), color);
      }
    }
  }

  const roughness = portrait ? 1 : 0.74;
  hill([
    [0, 175], [0.17, 153], [0.27, 203], [0.33, 181], [0.43, 262], [0.49, 285],
    [0.54, 282], [0.65, 208], [0.68, 219], [0.83, 117], [0.93, 154], [1, 122],
  ], gradient(140, 345, ...colors.ridges[0]), roughness);
  hill([
    [0, 148], [0.13, 187], [0.16, 181], [0.28, 244], [0.33, 228], [0.5, 307],
    [0.58, 290], [0.66, 255], [0.76, 251], [0.9, 189], [1, 179],
  ], gradient(170, 343, ...colors.ridges[1]), roughness);
  hill([
    [0, 190], [0.1, 227], [0.19, 212], [0.34, 278], [0.41, 275],
    [0.57, 327], [0.69, 257], [0.71, 264], [0.86, 214], [1, 235],
  ], gradient(221, 356, ...colors.ridges[2]), roughness * 0.7, 5);
  hill([
    [0, 249], [0.17, 254], [0.34, 302], [0.38, 299], [0.48, 342],
    [0.58, 361], [0.67, 338], [0.81, 276], [0.87, 270], [1, 235],
  ], gradient(260, 380, ...colors.ridges[3]), roughness * 0.68, 9);

  const mist = ctx.createRadialGradient(center, 311, 12, center, 311, 210);
  mist.addColorStop(0, colors.mist[0]);
  mist.addColorStop(1, colors.mist[1]);
  ctx.save();
  ctx.globalCompositeOperation = "source-atop";
  ctx.fillStyle = mist;
  ctx.fillRect(0, 0, width, 375);
  ctx.restore();
  hill([
    [0, 248], [0.2, 312], [0.32, 344], [0.39, 355], [0.53, 368],
    [0.61, 365], [0.77, 299], [0.93, 302], [1, 289],
  ], gradient(265, 390, ...colors.ridges[4]), 0.31, 14);

  // The lake darkens toward the banks. The reflection widens toward the viewer.
  ctx.fillStyle = gradient(368, 605, ...colors.lake);
  ctx.fillRect(0, 368, width, 300);
  const lake = ctx.createLinearGradient(0, 0, width, 0);
  const [edge, middle, clear] = colors.banks;
  [edge, middle, clear, middle, edge].forEach((color, i) => lake.addColorStop(i / 4, color));
  ctx.fillStyle = lake;
  ctx.fillRect(0, 368, width, 300);
  for (let i = 0; i < 1500; i++) {
    oval(random(0, width), random(369, 620), random(3, 39), random(0.35, 1.6),
         colors.ripples[random() < 0.53 ? 0 : 1]);
  }
  for (let i = 0; i < 245; i++) {
    const y = random(369, 621);
    const spread = (y - 369) * 0.45 + 30;
    const x = center + random(-spread, spread) * random();
    oval(x, y, random(1, 28), random(0.5, 1.95), colors.reflection[random() < 0.49 ? 0 : 1]);
  }

  hill([[0, 298], [0.22, 349], [0.28, 383], [0.445, 402]],
       gradient(312, 411, ...colors.slopes[0]), 0.32, 22, 405);
  hill([[0.54, 424], [0.64, 414], [0.76, 362], [0.87, 352], [1, 281]],
       gradient(278, 434, ...colors.slopes[1]), 0.32, 24, 426);
  hill([[0, 343], [0.11, 353], [0.19, 393], [0.32, 434], [0.34, 450], [0.49, 467]],
       gradient(347, 466, ...colors.slopes[2]), 0.26, 32, 469);
  hill([[0.43, 556], [0.58, 521], [0.67, 488], [0.72, 481], [0.82, 409], [1, 365]],
       gradient(365, 565, ...colors.slopes[3]), 0.32, 41, 558);
  hill([[0, 363], [0.09, 423], [0.16, 460], [0.29, 520], [0.43, 559], [0.62, 630], [0.66, 654]],
       colors.forest[0], 0.28, 61);
  hill([[0.33, 680], [0.55, 573], [0.77, 456], [0.9, 474], [1, 402]], colors.forest[1], 0.45, 68);

  function forest(left, color) {
    for (let i = 0; i < (portrait ? 38 : 98); i++) {
      const u = random() ** 1.25 * 0.35;
      const height = (1 - u * 2.42) * random(105, 320);
      tree(width * (left ? u : 1 - u), 565 + u * 370, height, color);
    }
  }
  hill([[0, 453], [0.19, 577], [0.4, 650]], colors.forest[2], 0.4, 52);
  forest(true, colors.forest[2]);
  hill([[0.61, 664], [0.86, 599], [1, 450]], colors.forest[3], 0.44, 60);
  forest(false, colors.forest[3]);

  // Fade the grain at the top where the illustration meets the page background.
  const image = ctx.getImageData(0, 0, canvas.width, canvas.height);
  for (let i = 0; i < image.data.length; i += 4) {
    const y = Math.floor(i / 4 / canvas.width);
    const grain = (random() + random() - 1) * Math.min(1, y / 150) * colors.grain;
    for (let channel = 0; channel < 3; channel++) image.data[i + channel] += grain;
  }
  ctx.putImageData(image, 0, 0);
  return canvas;
}
