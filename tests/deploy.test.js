const test = require("node:test"), assert = require("node:assert/strict");
const fs = require("node:fs"), os = require("node:os"), path = require("node:path");
const { spawnSync } = require("node:child_process");
function fixture(t) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "homeapp-deploy-test-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  fs.mkdirSync(path.join(root, "scripts"));
  fs.mkdirSync(path.join(root, "bin"));
  fs.copyFileSync(path.join(__dirname, "../scripts/deploy.sh"), path.join(root, "scripts/deploy.sh"));
  fs.copyFileSync(path.join(__dirname, "../deploy.sh"), path.join(root, "deploy.sh"));
  fs.copyFileSync(path.join(__dirname, "../.env.production.example"), path.join(root, ".env.production.example"));
  const log = path.join(root, "docker.log");
  fs.writeFileSync(path.join(root, "bin/docker"), `#!/usr/bin/env bash
printf '%s\\n' "$*" >> "$MOCK_DEPLOY_LOG"
if [[ "$*" == *"--check-config"* && "$MOCK_CONFIG_FAIL" == 1 ]]; then exit 1; fi
if [[ "$*" == *"up -d --wait"* && "$MOCK_HEALTH_FAIL" == 1 ]]; then exit 1; fi
`, { mode: 0o755 });
  const run = (action, extra = {}, input) => spawnSync("bash", [path.join(root, "deploy.sh"), action], {
    cwd: os.tmpdir(), input, encoding: "utf8", env: { ...process.env, PATH: path.join(root, "bin") + path.delimiter + process.env.PATH, MOCK_DEPLOY_LOG: log, ...extra },
  });
  return { root, log, run };
}
test("production init generates a private stable key without printing or executing the env file", (t) => {
  const f = fixture(t);
  assert.equal(f.run("init").status, 0);
  const config = path.join(f.root, ".env.production");
  const original = fs.readFileSync(config, "utf8");
  const key = original.match(/^FH_JWT_SECRET=([a-f0-9]{64})$/m)[1];
  assert.equal(fs.statSync(config).mode & 0o777, 0o600);
  assert.equal(f.run("init").status, 0);
  assert.equal(fs.readFileSync(config, "utf8"), original);
  assert(!f.run("init").stdout.includes(key));
  const marker = path.join(f.root, "should-not-exist");
  fs.appendFileSync(config, `\nTHIS_IS_NOT_SHELL=$(touch ${marker})\n`);
  assert.equal(f.run("start").status, 0);
  assert(!fs.existsSync(marker));
});
test("first setup saves literal secrets privately and preserves existing configuration on repeat", (t) => {
  const f = fixture(t);
  const password = "p'ass$word# with spaces\"\\end\\";
  const secret = "test-secret-$(touch should-not-exist)";
  const result = f.run("setup", {}, ["https://care.test.cn", "db.internal", "", "", "family", password, "invalid", "true", "wx2156558a74bbf375", secret, ""].join("\n"));
  assert.equal(result.status, 0, result.stderr);
  const file = path.join(f.root, ".env.production");
  const content = fs.readFileSync(file, "utf8");
  assert(content.includes('FH_MYSQL_PORT="3306"'));
  assert(content.includes('FH_MYSQL_NAME="family_handover"'));
  assert(content.includes('FH_MYSQL_TLS="true"'));
  assert(content.includes("FH_MYSQL_PASSWORD=" + JSON.stringify(password.replaceAll("$", () => "$$"))));
  assert(content.includes("WX_SECRET=" + JSON.stringify(secret.replaceAll("$", () => "$$"))));
  assert.equal(fs.statSync(file).mode & 0o777, 0o600);
  assert(!result.stdout.includes(secret));
  assert(!result.stdout.includes(password));
  assert(!fs.existsSync(f.log));
  assert.equal(f.run("setup").status, 0);
  assert.equal(fs.readFileSync(file, "utf8"), content);
});
test("interrupted setup removes partial files and does not leave a production config", (t) => {
  const f = fixture(t);
  assert.notEqual(f.run("setup", {}, "https://care.test.cn\n").status, 0);
  assert(!fs.existsSync(path.join(f.root, ".env.production")));
  assert(!fs.readdirSync(f.root).some((name) => name.startsWith(".env.production.setup.")));
  assert(!fs.existsSync(f.log));
});
test("unattended start without configuration stops before Docker and explains setup", (t) => {
  const f = fixture(t);
  const result = f.run("start");
  assert.notEqual(result.status, 0);
  assert(result.stderr.includes("deploy.sh setup"));
  assert(!fs.existsSync(f.log));
});
test("production start checks config before startup and waits for API health without starting MySQL", (t) => {
  const f = fixture(t); f.run("init");
  assert.equal(f.run("start").status, 0);
  const calls = fs.readFileSync(f.log, "utf8");
  assert(calls.includes("compose.prod.yaml"));
  assert(calls.includes("run --rm --no-deps -T api --check-config"));
  assert(calls.includes("up -d --wait --wait-timeout 120 api"));
  assert(calls.indexOf("--check-config") < calls.indexOf("up -d"));
  assert(!calls.includes(" mysql"));
  assert(!calls.includes("down"));
});
test("invalid production config stops deployment before creating the API service", (t) => {
  const f = fixture(t); f.run("init");
  assert.notEqual(f.run("start", { MOCK_CONFIG_FAIL: "1" }).status, 0);
  assert(!fs.readFileSync(f.log, "utf8").includes("up -d"));
});
test("failed health check returns failure and prints diagnostic logs", (t) => {
  const f = fixture(t); f.run("init");
  const result = f.run("start", { MOCK_HEALTH_FAIL: "1" });
  assert.notEqual(result.status, 0);
  assert(result.stderr.includes("启动或健康检查失败"));
  assert(!result.stdout.includes("应用已启动且数据库健康检查通过"));
  assert(fs.readFileSync(f.log, "utf8").includes("logs --tail=80 api"));
});
test("production stop preserves persistent volumes and the external database", (t) => {
  const f = fixture(t); f.run("init");
  assert.equal(f.run("stop").status, 0);
  const calls = fs.readFileSync(f.log, "utf8");
  assert(calls.includes("stop api"));
  assert(!calls.includes("down"));
  assert(!calls.includes("volume rm"));
});
