function halo(ctx, x, y, radius, ...colors) {
  const glow = ctx.createRadialGradient(x, y, 0, x, y, radius);
  colors.forEach((color, i) => glow.addColorStop(i / (colors.length - 1), color));
  ctx.fillStyle = glow;
  ctx.fillRect(x - radius, y - radius, 2 * radius, 2 * radius);
}

function stars({ ctx, oval, width }, height, count, seed) {
  const random = randomRange(seed);
  for (let i = 0; i < count; i++) {
    const x = random(0, width);
    const y = random(0, height);
    const r = random(0.35, 1.5);
    ctx.globalAlpha = random(0.28, 1);
    oval(x, y, r, r, random() < 0.85 ? "#e8f4ff" : "#fff0ca");
    if (i % 9 !== 0) continue;
    halo(ctx, x, y, r * 7, "#bfdbff66", "#8abaff00");
    ctx.fillStyle = "#fffbdd";
    ctx.beginPath();
    for (let j = 0; j < 8; j++) {
      const angle = j * Math.PI / 4;
      ctx.lineTo(x + Math.cos(angle) * r * (j % 2 ? 0.8 : 3.1),
                 y + Math.sin(angle) * r * (j % 2 ? 0.8 : 4.3));
    }
    ctx.fill();
  }
  ctx.globalAlpha = 1;
}

// Transparent overlay for the sky above the landscape.
function drawStars() {
  const sky = drawingSurface(1450, 520, 2);
  stars(sky, sky.height, 320, 7432);
  return sky.canvas;
}

function drawMoon({ ctx, scale, oval }, x, y, radius) {
  const illumination = 0.95;
  halo(ctx, x, y, radius * 2.1, "#ebffffb0", "#b6d9ff42", "#defaff00");
  ctx.save();
  ctx.shadowColor = "#d6f2ff";
  ctx.shadowBlur = 22 * scale;
  oval(x, y, radius, radius, "#4b6c8f");
  ctx.restore();

  ctx.save();
  ctx.translate(x, y);
  ctx.scale(radius, radius);
  ctx.rotate(0.58);
  // The illuminated area is a semicircle plus or minus half an ellipse.
  ctx.beginPath();
  ctx.arc(0, 0, 1, -Math.PI / 2, Math.PI / 2);
  const axis = 2 * illumination - 1;
  ctx.ellipse(0, 0, Math.abs(axis), 1, 0, Math.PI / 2, 3 * Math.PI / 2, axis < 0);
  const moon = ctx.createRadialGradient(0.24, 0.06, 0, 0.21, 0.06, 1.15);
  moon.addColorStop(0, "#fffdeb");
  moon.addColorStop(0.78, "#fffbea");
  moon.addColorStop(1, "#c3d7e6");
  ctx.fillStyle = moon;
  ctx.fill();
  ctx.clip();

  // Soft patches of lunar maria.
  for (const [dx, dy, r] of [
    [-0.5, 0.05, 0.36], [-0.47, -0.27, 0.29], [-0.19, -0.37, 0.32],
    [-0.21, 0.13, 0.19], [0.18, -0.48, 0.22], [0.43, -0.37, 0.26],
    [0.39, -0.04, 0.18], [0.59, -0.61, 0.14], [-0.59, 0.31, 0.14],
  ]) {
    halo(ctx, dx, dy, r, "#678bb636", "#8da6c12b", "#a7b9ce00");
  }
  ctx.restore();
}

function drawMoonlight(portrait) {
  return drawLandscape(portrait, {
    clouds: ["#b2d5fa25", "#95c5fa34"],
    ridges: [
      ["#334775", "#88aac6"],
      ["#293f68", "#6c8fb5"],
      ["#20375c", "#597c9a"],
      ["#182c52", "#355c7d"],
      ["#112445", "#2e5066"],
    ],
    mist: ["#a8e4ff59", "#89cfff00"],
    lake: ["#94bcdc", "#4481a2", "#163952"],
    banks: ["#0c2342", "#1c3b5b", "#29537800"],
    ripples: ["#b9e6ff3c", "#0e224652"],
    reflection: ["#fffde1cd", "#f4fbff89"],
    slopes: [
      ["#122242", "#264663"],
      ["#0e203b", "#1f3c59"],
      ["#0c1d36", "#16314b"],
      ["#0d1e38", "#11283f"],
    ],
    forest: ["#091a2c", "#061524", "#030e1c", "#030c17"],
    grain: 9,
  }, (surface, clouds) => {
    const { ctx, gradient, width, height } = surface;
    const radius = portrait ? 58 : 64;
    ctx.fillStyle = gradient(0, 334, "#0b172a", "#132849", "#254371", "#52769c", "#8bb7cd");
    ctx.fillRect(0, 0, width, height);
    halo(ctx, width / 2, 209, 335, "#b1ddff89", "#79bfff38", "#68a8ff00");
    stars(surface, 285, width * 0.18, 152492);
    drawMoon(surface, width / 2, 209, radius);
    clouds(radius);
  });
}
