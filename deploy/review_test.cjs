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
  rows[0].State = "indexed";
  rows[0].Key = "";
  const empty = Array.from({length:5}, (_,i) => ({...rows[0],ID:"plain"+i,Post:String(200+i)}));
  rows.unshift(...empty);
  const requests = [], errors = [];
  let leaves = false;
  const legacy = rows[rows.length - 1];
  const restored = Object.assign(rows.at(-2), {State:"imported", CurrentSources:"", Destination:"library", Label:"SFW"});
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
      Recovered:{[restored.ID]:true}, Missing:{[restored.ID]:true,[legacy.ID]:true}, Thumbnails: true, Refreshed:"2026-12-27T13:00:00Z", History: {Rows: rows}, Queued: Object.fromEntries(rows.filter(r=>r!==restored).map(r => [r.ID, true])),
      Revisions: {}, Expires: new Date(Date.now() + 600000).toISOString(),
    }});
    if (body.Op === "hydrate") {
      assert.equal(body.ID, rows[0].ID);
      if (rows[0] === empty[0]) {
        assert.deepEqual(body.Nearby, empty.slice(1).map(r => r.ID));
        rows.splice(0,5);
      } else Object.assign(rows[0], {State:"pending", Key:"sample"});
      return route.fulfill({json:true});
    }
    if (body.Op === "thumbnail") return route.fulfill({
      contentType:"image/png", headers:body.ID===restored.ID?{"X-Fizz-Text":"","X-Fizz-Author":"12345"}:{"X-Fizz-Text":"Blue+sky+%26+sea","X-Fizz-Name":"Kai+%26+Jo","X-Fizz-Handle":"kaijo"},
      body:Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64"),
    });
    if (body.Op === "confirm") {
      const action = requests.filter(r => r.Op === "prepare").at(-1);
      if (action.Action === "preview") return route.fulfill({contentType:"image/png",
        body:Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64")});
      if (leaves) rows.splice(rows.findIndex(r => r.ID === action.ID), 1);
      if (action.Label === "NSFW") return route.fulfill({status:400, contentType:"text/plain",body:"Couldn’t finish saving to Immich."});
      return route.fulfill({json:{message:"Saved to Immich as SFW."}});
    }
    if (body.Op === "usage" && body.Month==="2026-11")
      return route.fulfill({json:{report:{Month:"2026-11",Months:["2026-12","2026-11"],ReservedCents:760}}});
    if (body.Op === "usage") return route.fulfill({json:{report:{Month:"2026-12",Months:["2026-12","2026-11"],ReservedCents:770,TrackedFrom:"2026-12-28T13:30:00Z",EstimatedMicros:42000,Resources:[{Resource:"Owned reads",Count:12,Micros:12000},{Resource:"Posts",Count:2,Micros:10000},{Resource:"Users",Count:1,Micros:10000},{Resource:"Media",Count:2,Micros:10000}],Days:[{Feature:"2026-12-28",Cents:10,Reservations:3}],Features:[{Feature:"Imports",Cents:10,Reservations:3}],Charge:{Micros:590000,EstimateCents:770,Recorded:"2026-12-28T16:00:00Z"}}}});
    if (body.Op === "prepare")
      return route.fulfill({json: {ticket: "sample", pages: 1, reserved: 1}});
    errors.push(body.Op);
    return route.abort();
  });
  page.setDefaultTimeout(5000);
  await page.goto("https://sample.invalid/fizz/");
  const button = name => page.getByRole("button", {name, exact: true});
  const source = page.locator(".source-link");
  await page.getByText("Blue sky & sea").waitFor();
  await page.getByRole("heading", {name:"Kai & Jo"}).waitFor();
  await page.locator("#detail").getByText("@kaijo", {exact:true}).waitFor();
  assert.equal(requests.filter(r => r.Op === "thumbnail").length, 1);
  assert.equal(await source.getAttribute("href"), "https://x.com/i/status/100");
  assert.equal(await page.locator(".entry:visible").count(), 0);
  assert.equal(await page.evaluate(async () => {
    await document.fonts.ready;
    return [...document.fonts].filter(f => f.status === "loaded").length;
  }), 2);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
  await page.screenshot({path: "review-" + width + ".png", fullPage: true});
  const focused = locator => locator.evaluate(el => el === document.activeElement);
  const swatches = page.locator(".swatch");
  await swatches.nth(1).press("Enter");
  assert.ok(await focused(swatches.nth(1)), "palette lost focus");
  assert.equal(await swatches.nth(1).getAttribute("aria-pressed"),"true");
  await swatches.first().press("Space");
  await page.locator("#refresh").press("Enter");
  assert.ok(await focused(button("Cancel")));
  await page.keyboard.press("Escape");
  assert.ok(await focused(page.locator("#refresh")));
  for (const [name, action, label] of [
    ["Import as SFW", "resolve", "SFW"], ["Import as NSFW", "resolve", "NSFW"],
    ["Skip item", "skip", ""], ["Preview", "preview", ""],
  ]) {
    await button(name).click();
    await page.waitForFunction(() => !document.body.inert);
    const req = requests.filter(r => r.Op === "prepare").at(-1);
    assert.deepEqual([req.Action, req.ID, req.Label], [action, rows[0].ID, label]);
    assert.equal(await page.getByRole("dialog").count(), 0);
    if (label) assert.equal(await page.locator("#toast").textContent(), label === "NSFW" ? "Couldn’t finish saving to Immich." : "Saved to Immich as SFW.");
    assert.equal(requests.filter(r => r.Op === "confirm").length, requests.filter(r => r.Op === "prepare").length);
  }
  assert.ok(await focused(button("Close preview")));
  await page.keyboard.press("Escape");
  assert.ok(await focused(button("Preview")));
  await button("Next item").click();
  await button("List").click();
  await page.locator("#more").press("Enter");
  assert.ok(await focused(page.locator(".entry").nth(50)));
  await page.locator(".entry").last().click();
  await button("Single view").click();
  assert.equal(await source.getAttribute("href"), "https://x.com/i/status/152");
  assert.ok(await button("Next item").isDisabled());
  await page.getByText(/No saved details for this item/).waitFor();
  assert.equal(await button("Preview").count(),0);
  assert.ok(!requests.some(r=>r.Op==="thumbnail" && r.ID===legacy.ID));
  await page.locator('#nav [data-page="1"]').click();
  await button("Bookmarks").click();
  await button("Clear filters").click();
  assert.equal(await button("All sources").getAttribute("aria-pressed"),"true");
  await page.locator('#nav [data-page="2"]').click();
  await page.locator("#filter").selectOption("imported");
  await page.locator(".entry").click();
  assert.equal(await source.getAttribute("href"), "https://x.com/i/status/151");
  await page.getByText("Creator ID 12345").first().waitFor({timeout:3000});
  await page.locator(".poster").waitFor({timeout:3000});
  assert.equal(await button("Preview").count(),0);
  await page.screenshot({path:"review-recovered-"+width+".png",fullPage:true});
  assert.deepEqual(errors, []);
  assert.equal(requests.filter(r => r.Op === "hydrate").length, 2);
  for (const full of [false,true]) {
    await page.locator("#refresh").click();
    const option = page.getByRole("checkbox",{name:"Full refresh including removals"});
    assert.equal(await option.isChecked(),false);
    if (full) await option.check();
    else await page.screenshot({path:"review-refresh-"+width+".png",fullPage:true});
    await page.locator("#yes").click();
    await page.waitForFunction(() => !document.body.inert);
    assert.equal(requests.filter(r=>r.Op==="prepare").at(-1).Action,full?"full":"refresh");
  }
  await page.locator('#nav [data-page="3"]').click();
  await page.getByText("$0.59", {exact:true}).waitFor();
  assert.doesNotMatch(await page.locator("#usage").textContent(), /Before tracking|\$7.70|Fizz request budget/);
  await page.getByText("$0.042", {exact:true}).waitFor();
  assert.equal(await page.locator("#spend").isVisible(),false);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth),width);
  await page.screenshot({path:"review-usage-"+width+".png", fullPage:true});
  await page.getByText("Request activity",{exact:true}).click();
  await page.getByText("Imports",{exact:true}).waitFor();
  await page.getByText("2026-12-28",{exact:true}).waitFor();
  await page.locator("#period").focus();
  await page.locator("#period").selectOption("2026-11");
  await page.getByText("No tracked reads",{exact:true}).waitFor();
  assert.ok(await focused(page.locator("#period")));
  assert.doesNotMatch(await page.locator("#usage").textContent(),/Before tracking|\$0.59|\$7.60/);
  await page.getByText("Add console total",{exact:true}).click();
  await page.locator("#spend").fill("0.18");
  await page.locator("#spend").press("Enter");
  await page.getByRole("dialog").waitFor();
  assert.equal(requests.at(-1).Month,"2026-11");
  assert.equal(requests.at(-1).ActualUSD,"0.18");
  await page.locator("#cancel").click();
  await page.locator("#spend:focus").waitFor({timeout:1500});
  await button("Review total").click();
  await page.getByRole("dialog").waitFor();
  assert.ok(await focused(button("Cancel")));
  await page.keyboard.press("Escape");
  await page.getByRole("dialog").waitFor({state:"hidden"});
  // A saved or skipped item leaves the queue. The item after it takes its place.
  leaves = true;
  await page.goto("https://sample.invalid/fizz/");
  for (let i = 0; i < 3; i++) await button("Next item").click();
  for (const name of ["Import as SFW", "Skip item"]) {
    const next = rows[4].Post;
    await button(name).click();
    await page.locator(`.source-link[href$="/${next}"]`).waitFor();
  }
  assert.deepEqual(errors, []);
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
