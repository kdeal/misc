// Run from readwise-lite/. The demo always starts with fresh sample data.
const assert = require('node:assert/strict');
const { execFileSync, spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const readline = require('node:readline');
const { chromium } = require('playwright');

async function capture(page, origin, tmp, output) {
    // Hold still pages without repeatedly capturing them. Scroll frames are
    // real browser screenshots so the app's scroll listener runs throughout.
    const frames = [];
    async function frame(seconds, name) {
        const file = frames.length + '.png';
        const image = await page.screenshot({path: path.join(tmp, file)});
        if (name) fs.writeFileSync(path.join(output, name + '.png'), image);
        frames.push("file '" + file + "'\nduration " + seconds);
    }
    async function swipe() {
        const start = await page.evaluate(() => scrollY);
        for (let i = 1; i <= 15; i++) {
            const y = start + 700 * (1 - Math.cos(Math.PI * i / 15)) / 2;
            await page.evaluate(y => window.scrollTo(0, y), y);
            await frame(1 / 25);
        }
        await frame(0.65);
        await page.locator('#save').filter({hasText: 'Saved'}).waitFor();
        await frame(1.7);
    }

    await page.goto(origin);
    await frame(2.5, 'library');
    await page.getByRole('link', {name: 'Later', exact: true}).tap();
    await frame(1.6);
    const article = page.locator('a[href^="/articles/tide"]');
    await article.tap();
    await page.getByText('Saved 0%', {exact: true}).waitFor();
    await frame(3, 'article');
    await swipe();
    await swipe();
    const y = await page.evaluate(() => scrollY);
    assert.ok(y > 0);
    const saved = await page.locator('#save').innerText();
    await page.locator('#library').tap();
    await article.waitFor();
    assert.ok((await article.innerText()).includes(saved.split(' ')[1] + ' read'));
    await frame(2);
    await article.tap();
    await page.getByText(saved, {exact: true}).waitFor();
    const restored = await page.evaluate(() => scrollY);
    assert.ok(Math.abs(y - restored) <= 1, 'scroll position was not restored');
    await frame(3);
    await page.locator('#manage').tap();
    await page.getByLabel('Tag name').fill('Coast');
    await frame(1.4);
    await page.getByText('Add tag').tap();
    await page.getByLabel('Remove Coast').waitFor();
    await frame(1.6, 'manage');
    await page.getByLabel('Remove Field notes').tap();
    await page.getByLabel('Remove Field notes').waitFor({state: 'detached'});
    await frame(1.4);
    await page.getByText('Archive article').tap();
    await page.waitForURL(origin + '/?location=later');
    assert.equal(await article.count(), 0);
    await frame(2);
    await page.getByRole('link', {name: 'Archive', exact: true}).tap();
    await article.waitFor();
    assert.ok((await article.innerText()).includes(saved.split(' ')[1] + ' read'));
    await frame(2);
    console.log(saved, 'and restored at', restored, 'CSS pixels');

    fs.writeFileSync(path.join(tmp, 'frames.txt'), frames.join('\n') + "\nfile '" + (frames.length - 1) + ".png'\n");
    execFileSync('ffmpeg', ['-loglevel', 'error', '-y', '-f', 'concat', '-i', 'frames.txt',
        '-vf', 'fps=25', '-c:v', 'libx264', '-crf', '16', '-pix_fmt', 'yuv420p',
        '-movflags', '+faststart', path.join(output, 'walkthrough.mp4')], {cwd: tmp});
}

async function main() {
    const output = path.resolve(process.argv[2] || 'captures');
    fs.mkdirSync(output, {recursive: true});
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'kindle-capture-'));
    const binary = path.join(tmp, 'fake-readwise');
    let demo, browser;
    try {
        execFileSync('go', ['build', '-o', binary, './cmd/fake-readwise']);
        demo = spawn(binary, ['-addr', '127.0.0.1:0'], {stdio: ['ignore', 'pipe', 'inherit']});
        const lines = readline.createInterface({input: demo.stdout});
        const {value: origin} = await lines[Symbol.asyncIterator]().next();
        assert.ok(origin, 'fake server failed to start');
        browser = await chromium.launch({executablePath: process.env.CHROMIUM_PATH});
        const page = await browser.newPage({
            viewport: {width: 632, height: 840}, deviceScaleFactor: 2,
            isMobile: true, hasTouch: true
        });
        page.setDefaultTimeout(10000);
        await capture(page, origin, tmp, output);
        console.log('Wrote screenshots and walkthrough to', output);
    } finally {
        if (demo) demo.kill();
        if (browser) await browser.close();
        fs.rmSync(tmp, {recursive: true, force: true});
    }
}

main().catch(error => { console.error(error); process.exitCode = 1; });
