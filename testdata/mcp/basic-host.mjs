// Shows the diagram view in the ext-apps reference host in headless Chrome and
// uses its buttons. Started by TestInReferenceHost in internal/mcpserver.
import { createRequire } from "node:module";
import { join } from "node:path";
const { chromium } = createRequire(join(process.env.NODE_TOOLS, "x.js"))("playwright-core");
const shots = process.env.SHOTS;

// The policy the specification asks for when a view declares none. basic-host
// itself is looser, so a second pass uses this one.
const STRICT = "default-src 'none'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; media-src 'self' data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'self'";
const TITLE = 'Orders <img src=x onerror="document.title=1">';
const ARGS = {
  title: TITLE,
  graph: {
    "tv_aws_users.users": ["aws_alb.web"], "aws_vpc.main": ["aws_subnet.app"], "aws_subnet.app": ["aws_alb.web", "aws_lambda_function.api"],
    "aws_alb.web": ["aws_lambda_function.api"], "aws_lambda_function.api": ["aws_dynamodb_table.orders", "aws_kms_key.key"],
  },
  flows: { order: { steps: [{ resource: "aws_alb.web -> aws_lambda_function.api", detail: "Places an order" }] } },
};

let failed = 0;
const check = (name, ok, detail = "") => { if (!ok) failed++; console.log(`${ok ? "ok  " : "FAIL"} ${name}${detail ? "  [" + detail + "]" : ""}`); };

const browser = await chromium.launch({ channel: "chrome", headless: true });
console.log("browser", browser.version());
for (const strict of [false, true]) {
  const mode = strict ? "strict" : "default";
  console.log(`--- ${strict ? "the policy of the specification" : "basic-host's own policy"}`);
  const page = await browser.newPage({ viewport: { width: 1200, height: 1100 } });
  const log = [], urls = [];
  page.on("console", (m) => log.push(m.text()));
  page.on("pageerror", (e) => log.push("pageerror " + e.message));
  page.on("request", (r) => urls.push(r.url()));
  await page.route("**/sandbox.html*", async (route) => {
    const res = await route.fetch();
    const policy = strict ? STRICT : res.headers()["content-security-policy"];
    console.log("policy:", policy);
    await route.fulfill({ response: res, headers: { ...res.headers(), "content-security-policy": policy } });
  });
  await page.goto("http://localhost:8080/index.html");
  const tool = page.locator("select").nth(1);
  await tool.locator("option", { hasText: "render_graph" }).waitFor({ state: "attached" });
  const offered = await tool.locator("option").allTextContents();
  check("the host hides diagram_file", !offered.includes("diagram_file") && offered.length > 0, offered.join(", "));
  await tool.selectOption({ label: "render_graph" });
  await page.locator("textarea").fill(JSON.stringify(ARGS));
  await page.locator('button[type="submit"]').click();

  let view;
  for (let i = 0; i < 300 && !view; i++) {
    for (const f of page.frames()) if (await f.locator("#stage").count().catch(() => 0)) view = f;
    if (!view) await page.waitForTimeout(100);
  }
  check("view mounted", !!view, `${page.frames().length} frames`);
  await view.locator("#diagram").waitFor({ state: "visible" });
  check("the title is text", (await view.locator("#title").textContent()) === TITLE);
  check("no markup injected", (await view.locator("h1 img").count()) === 0);
  const subtitle = await view.locator("#subtitle").textContent();
  check("subtitle", subtitle === "AWS · 7 nodes", subtitle);
  await view.waitForFunction(() => document.getElementById("diagram").src.startsWith("data:image/svg+xml"), null, { timeout: 10000 });
  check("the SVG came through diagram_file", true);
  await page.waitForTimeout(300);
  const size = await view.locator("#diagram").evaluate((i) => [i.complete, i.naturalWidth, i.naturalHeight, i.src.length]);
  check("SVG decoded", size[0] && size[1] > 0, `${size[1]}x${size[2]}, ${size[3]} characters`);
  check("warning listed", (await view.locator("#warnings li").count()) === 1, await view.locator("#warnings").textContent());
  await page.screenshot({ path: join(shots, `view-${mode}.png`) });

  const before = await view.locator("#diagram").evaluate((i) => i.style.transform);
  await view.locator("#zoomin").click();
  check("zoom", before !== (await view.locator("#diagram").evaluate((i) => i.style.transform)));
  await view.locator("#fit").click();
  for (const [button, text] of [["open", "Opened the image"], ["edit", "Opened the draw.io file"], ["reveal", "Opened the folder"]]) {
    await view.locator("#" + button).click();
    await view.waitForFunction((t) => document.getElementById("status").textContent.startsWith(t), text, { timeout: 10000 }).catch(() => {});
    const status = await view.locator("#status").textContent();
    check(`button ${button}`, status.startsWith(text), status);
  }
  await view.locator("#source").click();
  await view.waitForFunction(() => document.getElementById("graph").textContent.includes("aws_dynamodb_table.orders"));
  check("Source shows the graph", Object.keys(JSON.parse(await view.locator("#graph").textContent())).length === 5);
  await view.locator("#tab-annotations").click();
  await view.waitForFunction(() => document.getElementById("graph").textContent.includes("Places an order"));
  check("Source shows the annotations", true);
  await view.locator("#copy").click();
  await page.waitForTimeout(300);
  console.log("copy:", await view.locator("#status").textContent());
  await view.locator("#fullscreen").click();
  await view.waitForFunction(() => document.body.classList.contains("fullscreen"));
  await page.waitForTimeout(300);
  const visible = await view.evaluate(() => { const r = document.getElementById("graph").getBoundingClientRect(); return [Math.round(r.top), Math.round(r.bottom), innerHeight]; });
  check("the source is in sight in full screen", visible[1] <= visible[2], visible.join(", "));
  await page.screenshot({ path: join(shots, `view-${mode}-fullscreen.png`) });

  const seen = log.length; // the probe below causes messages of its own
  const net = await view.evaluate(() => fetch(location.origin + "/sandbox.html").then(() => "allowed", () => "blocked"));
  if (strict) check("probe: the strict policy is in force", net === "blocked", net);
  const bad = log.slice(0, seen).filter((l) => /Content Security Policy|pageerror/i.test(l));
  check("no policy violations or errors", bad.length === 0, bad.slice(0, 2).join(" | ").slice(0, 300));
  const other = [...new Set(urls.filter((u) => !/^(data|blob|about):/.test(u) && !/^http:\/\/localhost:(3001|8080|8081)\//.test(u)))];
  check("nothing left the machine", other.length === 0, other.join(" "));
  await page.close();
}
await browser.close();
process.exit(failed ? 1 : 0);
