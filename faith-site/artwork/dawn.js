function drawDawn(portrait) {
  return drawLandscape(portrait, {
    clouds: ["#fffdf39c", "#fffdf386"],
    ridges: [
      ["#c9b7a6", "#ffdcac"],
      ["#959d95", "#ebccaa"],
      ["#768e88", "#d0c8a5"],
      ["#537971", "#adba96"],
      ["#3d6963", "#91a68c"],
    ],
    mist: ["#ffd39765", "#ffc58300"],
    lake: ["#ffddaa", "#eeb985", "#71978c"],
    banks: ["#52827f", "#84a9a1", "#92b1aa00"],
    ripples: ["#ffedc033", "#4d746d1e"],
    reflection: ["#fff7cabb", "#fff4bd80"],
    slopes: [
      ["#305c59", "#749487"],
      ["#1e4947", "#668879"],
      ["#214f4b", "#54776a"],
      ["#295350", "#315c55"],
    ],
    forest: ["#204942", "#163d39", "#103733", "#102f30"],
    grain: 13,
  }, ({ ctx, width, height, gradient, oval }, clouds) => {
    const center = width / 2;
    const radius = portrait ? 65 : 72;
    ctx.fillStyle = gradient(0, 332, "#fcf8ef", "#fcf5e7", "#ffe6bd", "#ffca8e");
    ctx.fillRect(0, 0, width, height);
    const glow = ctx.createRadialGradient(center, 222, radius, center, 222, 350);
    glow.addColorStop(0, "#ffdb8a");
    glow.addColorStop(0.45, "#ffebaa82");
    glow.addColorStop(1, "#ffda9a00");
    ctx.fillStyle = glow;
    ctx.fillRect(0, 0, width, height);
    oval(center, 222, radius, radius, "#fffee7");
    clouds(radius);

    const bird = new Path2D("M-15 -4 Q-5 -4 0 2 Q6 -5 15 -5 Q6 -3 1 5 L-1 5 Q-6 -2 -15 -4");
    const flock = center + (portrait ? 140 : 280);
    for (const [x, y, size, angle] of [
      [0, 100, 1, -0.19], [55, 120, 0.72, 0.27], [-46, 136, 0.57, -0.1],
      [96, 72, 0.83, 0.08], [36, 82, 0.48, -0.27],
    ]) {
      ctx.save();
      ctx.translate(flock + x, y);
      ctx.rotate(angle);
      ctx.scale(size, size);
      ctx.fillStyle = "#324a46";
      ctx.fill(bird);
      ctx.restore();
    }
  });
}
