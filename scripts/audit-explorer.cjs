// Optional local audit. Pass HTML files and an output directory outside Git.
const assert = require("node:assert/strict");
const { pathToFileURL } = require("node:url");
const { join } = require("node:path");
const { Script } = require("node:vm");
const { chromium } = require("playwright-core");

async function audit(browser, path, width, dest) {
  const page = await browser.newPage({ viewport:{width,height:width===390?844:900}, offline:true });
  const errors = [];
  page.on("console", m => { if (m.type() === "error") errors.push(m.text()); });
  page.on("pageerror", e => errors.push(e.message));
  page.on("request", r => { if(!r.url().startsWith("file:")) errors.push("Nonlocal request"); });
  await page.goto(pathToFileURL(path).href);
  for (const block of await page.locator("script").allTextContents()) new Script(block);
  assert.deepEqual(errors, []);
  const count = await page.locator("#proofs button").count();
  assert.ok(count > 0);
  assert.equal(await page.locator(".math-error,.katex-error").count(),0);
  if (await page.locator("#formula").isVisible()) assert.equal(await page.locator("math").count(),1);
  await page.screenshot({path:dest+".png",fullPage:true});
  let edges = 0;
  for(let i=0;i<count;i++){
    await page.locator("#proofs button").nth(i).click();
    assert.ok(await page.locator("#code").textContent());
    const before = await page.locator("#code").textContent();
    await page.locator("#goal").click();
    assert.notEqual(await page.locator("#code").textContent(),before);
    await page.locator("#proof").click();
    const deps = page.locator(".vertex[role=button]");
    edges+=await deps.count();
    if (await deps.count()) {
      await deps.first().click();
      assert.notEqual(await page.locator("#code").textContent(),before);
      await page.locator("#reset").click();
      assert.equal(await page.locator("#code").textContent(),before);
    }
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  }
  await page.locator("#index summary").click();
  await page.locator("#search").fill("nonexistent_declaration_xyz");
  assert.equal(await page.locator("#results button").count(),0);
  await page.locator("#search").fill("");
  const initialHash = await page.evaluate(() => location.hash);
  const unselected = page.locator('#results button[aria-pressed="false"]');
  const hasOther = (await unselected.count()) > 0;
  await (hasOther ? unselected.first() : page.locator("#results button").first()).click();
  const savedHash = await page.evaluate(() => location.hash);
  const savedCode = await page.locator("#code").textContent();
  assert.match(savedHash, /^#\d+\.\d+$/);
  if (hasOther) assert.notEqual(savedHash, initialHash);
  await page.reload();
  assert.equal(await page.evaluate(() => location.hash), savedHash);
  assert.equal(await page.locator("#code").textContent(), savedCode);
  await page.locator("#ledger summary").click();
  assert.ok(await page.locator("#audit").isVisible());
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await page.screenshot({path:dest+"-audit.png",fullPage:true});
  if (await page.locator("#point").isVisible()) {
    const end=await page.locator("#reading").textContent();
    await page.locator("#point").press("Home");
    assert.notEqual(await page.locator("#reading").textContent(),end);
  }
  assert.deepEqual(errors,[]);
  console.log({width, count, edges, errors});
  await page.close();
}

(async()=>{
  const [dest,...files]=process.argv.slice(2);
  assert.ok(files.length,"Usage: node scripts/audit-explorer.cjs OUTPUT_DIR HTML...");
  const browser=await chromium.launch();
  try {
    for(const [i,path] of files.entries()) for(const width of [1440,390])
      await audit(browser,path,width,join(dest,"preview-"+i+"-"+width));
  } finally { await browser.close(); }
})().catch(e=>{console.error(e); process.exitCode=1;});
