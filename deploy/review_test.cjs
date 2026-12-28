// Only serve the built frontend and deterministic fixtures. No external network.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const { chromium } = require("playwright-core");

async function check(browser, width, height) {
  const page = await browser.newPage({ viewport: {width, height}, reducedMotion: "reduce" });
  const rows = Array.from({length: 53}, (_, i) => ({
    ID: "sample" + String(i).padStart(6, "0"), Post: String(100 + i),
    Kind: "video", State: "review", Key: "sample",
    Sources: "likes", CurrentSources: "likes", Attempts: 0,
  }));
  const requests = [], errors = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.route("**/*", route => {
    const req = route.request();
    const url = new URL(req.url());
    assert.equal(url.origin, "https://sample.invalid");
    if (url.pathname === "/fizz/") return route.fulfill({
      contentType: "text/html; charset=utf-8",
      body: fs.readFileSync("_site/index.html", "utf8").replace("<html ", "<html data-access "),
    });
    if (["/fizz/app.js", "/fizz/app.css"].includes(url.pathname))
      return route.fulfill({path: "_site/" + url.pathname.slice(6)});
    assert.equal(url.pathname, "/fizz/api");
    const body = req.postDataJSON();
    requests.push(body);
    if (body.Op === "read") return route.fulfill({json: {
      History: {Rows: rows}, Queued: Object.fromEntries(rows.map(r => [r.ID, true])),
      Revisions: {}, Expires: new Date(Date.now() + 600000).toISOString(),
    }});
    if (body.Op === "prepare")
      return route.fulfill({json: {ticket: "sample", pages: 1, reserved: 1}});
    errors.push(body.Op);
    return route.abort();
  });
  page.setDefaultTimeout(5000);
  await page.goto("https://sample.invalid/fizz/");
  const button = name => page.getByRole("button", {name, exact: true});
  const source = page.locator(".source-link");
  await source.waitFor();
  assert.equal(await source.getAttribute("href"), "https://x.com/i/status/100");
  assert.equal(await page.locator(".entry:visible").count(), 0);
  assert.equal(await page.evaluate(async () => {
    await document.fonts.ready;
    return [...document.fonts].filter(f => f.status === "loaded").length;
  }), 2);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
  await page.screenshot({path: "review-" + width + ".png", fullPage: true});
  for (const [name, action, label] of [
    ["Import as SFW", "resolve", "SFW"], ["Import as NSFW", "resolve", "NSFW"],
    ["Skip item", "skip", ""], ["Preview", "preview", ""],
  ]) {
    await button(name).click();
    await page.getByRole("dialog").waitFor();
    const req = requests.at(-1);
    assert.deepEqual([req.Op, req.Action, req.ID, req.Label], ["prepare", action, rows[0].ID, label]);
    await button("Cancel").click();
  }
  await button("Next item").click();
  await button("List").click();
  await page.locator("#more").click();
  await page.locator(".entry").last().click();
  await button("Single view").click();
  assert.equal(await source.getAttribute("href"), "https://x.com/i/status/152");
  assert.ok(await button("Next item").isDisabled());
  await button("Previous item").click();
  assert.equal(await source.getAttribute("href"), "https://x.com/i/status/151");
  assert.deepEqual(errors, []);
  assert.deepEqual(requests.map(r => r.Op), ["read","prepare","prepare","prepare","prepare"]);
  await page.close();
}

(async () => {
  const browser = await chromium.launch({channel: "chrome"});
  try {
    await check(browser, 1200, 860);
    await check(browser, 390, 844);
  } finally {
    await browser.close();
  }
})();
