// pnpm release <android|ios|macos|windows|linux> <build-number>
// Starts the platform's release workflow on GitHub Actions (see apps/native/RELEASE.md).
//
// ios and macos run on this Mac by default (the self-hosted runner labeled release-mac): the script starts the
// runner if it isn't running, follows the run until it ends and stops the runner again, also on Ctrl+C.
// SAKDULUR_MACOS_RUNNER=github runs them on a GitHub-hosted Mac instead.
import { spawn, spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, openSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const [platform, buildNumber] = process.argv.slice(2);
const env = process.env;

const workflows = {
  android: {
    file: "native-android-play-store.yml",
    inputs: { track: env.SAKDULUR_ANDROID_TRACK || "internal", status: env.SAKDULUR_ANDROID_STATUS || "completed" },
  },
  ios: {
    file: "native-ios-app-store.yml",
    inputs: { export_method: env.SAKDULUR_IOS_EXPORT_METHOD || "app-store-connect" },
    mac: true,
  },
  macos: { file: "native-macos-app-store.yml", inputs: {}, mac: true },
  windows: { file: "native-windows-msix.yml", inputs: {} },
  linux: {
    file: "native-linux-snapcraft.yml",
    inputs: { channel: env.SAKDULUR_SNAP_CHANNEL || "stable" },
  },
};
const macWorkflows = Object.values(workflows)
  .filter((item) => item.mac)
  .map((item) => item.file);

const workflow = workflows[platform];
if (!workflow) fail(`Usage: pnpm release <${Object.keys(workflows).join("|")}> <build-number>`);
if (!/^[1-9]\d*$/.test(buildNumber ?? "")) fail("Build number must be a positive integer, for example: pnpm release android 100");

const macosRunner = env.SAKDULUR_MACOS_RUNNER || "self-hosted";
if (!["self-hosted", "github"].includes(macosRunner)) fail("SAKDULUR_MACOS_RUNNER must be self-hosted or github");
const local = Boolean(workflow.mac) && macosRunner === "self-hosted";
const runnerDir = env.SAKDULUR_RUNNER_DIR || "/Volumes/Reza PM9A1/actions-runner/sakdulur";
if (local && !existsSync(join(runnerDir, "run.sh"))) {
  fail(
    `No runner in ${runnerDir}; set it up first (apps/native/RELEASE.md, "Self-hosted Mac runner"), ` +
      "set SAKDULUR_RUNNER_DIR, or use SAKDULUR_MACOS_RUNNER=github.",
  );
}
// The runner this script started, stopped again at the end, and the run it follows.
let runner = null;
let runId = null;

const build = Number(buildNumber);
// SAKDULUR_RELEASE_VERSION keeps a version while only the build goes up (e.g. a new build of 1.0.0 in review).
const version = env.SAKDULUR_RELEASE_VERSION || `${Math.floor(build / 100)}.${Math.floor((build % 100) / 10)}.${build % 10}`;
if (!/^\d+\.\d+\.\d+$/.test(version)) fail("SAKDULUR_RELEASE_VERSION must look like 1.2.3");
const ref = env.SAKDULUR_RELEASE_REF || currentBranch();

run(["auth", "status"], "GitHub CLI is not signed in. Run `gh auth login` first.");

// GitHub keeps showing a stopped runner as online for a few minutes, so check for the process on this Mac.
if (local && !isRunnerRunning()) runner = startRunner();

const args = ["workflow", "run", workflow.file, "--ref", ref, "-f", `build_number=${buildNumber}`, "-f", `version=${version}`];
const inputs = workflow.mac ? { ...workflow.inputs, macos_runner: macosRunner } : workflow.inputs;
for (const [key, value] of Object.entries(inputs)) args.push("-f", `${key}=${value}`);
const dispatchedAt = Date.now();
run(args);

console.log(
  [
    `Started ${workflow.file}: Sakdulur ${version} (build ${buildNumber}) for ${platform} from ${ref}.`,
    ...(workflow.mac ? [`Runs on: ${local ? "this Mac (self-hosted runner)" : "a GitHub-hosted Mac"}.`] : []),
    `Watch it: gh run list --workflow ${workflow.file} --limit 5`,
  ].join("\n"),
);
if (!local) process.exit(0);

// The runner has to stay up until the run ends, so follow it here.
runId = findRunId(workflow.file, dispatchedAt);
if (!runId) {
  stopRunner();
  fail(`Couldn't find the run. Check gh run list --workflow ${workflow.file}.`);
}
console.log(`\nFollowing run ${runId} (Ctrl+C stops following and the runner).\n`);
spawnSync("gh", ["run", "watch", runId, "--exit-status"], { stdio: "inherit" });
// gh run watch also exits on a network error or an API hiccup; stopping the runner then would kill the job
// mid-build, so keep following until GitHub reports the run as completed.
while (runField(runId, "status") !== "completed") {
  console.log(`Run ${runId} is still going; following it again.`);
  sleep(15_000);
  spawnSync("gh", ["run", "watch", runId, "--exit-status"], { stdio: "inherit" });
}
const conclusion = runField(runId, "conclusion");
stopRunner();
process.exit(conclusion === "success" ? 0 : 1);

function isRunnerRunning() {
  return spawnSync("pgrep", ["-f", `${runnerDir}/bin/Runner.Listener`]).status === 0;
}

// Started from Terminal, not as a launchd service: the runner lives on the external SSD, and macOS doesn't let
// background services read external drives.
function startRunner() {
  const logPath = join(mkdtempSync(join(tmpdir(), "sakdulur-runner-")), "runner.log");
  const log = openSync(logPath, "a");
  // detached: its own process group, stopped as a whole (run.sh and Runner.Listener).
  const child = spawn("./run.sh", [], { cwd: runnerDir, detached: true, stdio: ["ignore", log, log] });
  console.log(`Started the Mac runner (log: ${logPath}).`);

  for (const signal of ["SIGINT", "SIGTERM"]) {
    process.on(signal, () => {
      stopRunner();
      process.exit(130);
    });
  }

  // Wait until it listens for jobs, so the job gets picked up.
  for (let i = 0; i < 40; i++) {
    sleep(1500);
    if (readFileSync(logPath, "utf8").includes("Listening for Jobs")) return child;
    if (child.exitCode !== null) break;
  }
  try {
    process.kill(-child.pid, "SIGINT");
  } catch {}
  fail(`The Mac runner didn't start. See ${logPath} and apps/native/RELEASE.md.`);
}

function stopRunner() {
  if (!runner) return;
  // Another Apple release (pnpm release ios and macos at once) uses the same runner; leave it up for that one.
  const others = macWorkflows.flatMap((file) => activeRuns(file)).filter((id) => id !== runId);
  if (others.length) {
    console.log(
      `Left the Mac runner running (pid ${runner.pid}) for run ${others.join(", ")}; ` +
        `stop it afterwards with: kill -INT -${runner.pid}`,
    );
    runner = null;
    return;
  }
  try {
    // The runner stops cleanly on SIGINT, like Ctrl+C.
    process.kill(-runner.pid, "SIGINT");
  } catch {}
  runner = null;
  // Wait until it has really exited: a release started right after this one
  // must not see a runner that is still shutting down and skip starting its own
  // (the iOS job then stays queued with no runner).
  for (let i = 0; i < 120 && isRunnerRunning(); i++) spawnSync("sleep", ["0.5"]);
  console.log("Stopped the Mac runner.");
}

function activeRuns(file) {
  const ids = [];
  for (const status of ["queued", "pending", "waiting", "in_progress"]) {
    const result = spawnSync(
      "gh",
      ["run", "list", "--workflow", file, "--status", status, "--limit", "10", "--json", "databaseId"],
      { encoding: "utf8" },
    );
    if (result.status !== 0) continue;
    for (const item of JSON.parse(result.stdout || "[]")) ids.push(String(item.databaseId));
  }
  return ids;
}

// The run started by this dispatch: the newest workflow_dispatch run of the workflow created after it. gh workflow
// run doesn't print the run ID.
function findRunId(file, since) {
  for (let i = 0; i < 20; i++) {
    sleep(3000);
    const result = spawnSync(
      "gh",
      ["run", "list", "--workflow", file, "--event", "workflow_dispatch", "--limit", "5", "--json", "databaseId,createdAt"],
      { encoding: "utf8" },
    );
    if (result.status !== 0) continue;
    const runs = JSON.parse(result.stdout || "[]").filter((item) => Date.parse(item.createdAt) >= since - 10_000);
    if (runs.length) return String(runs[0].databaseId);
  }
  return null;
}

function runField(id, field) {
  const result = spawnSync("gh", ["run", "view", id, "--json", field, "--jq", `.${field}`], { encoding: "utf8" });
  return result.status === 0 ? result.stdout.trim() : "";
}

function sleep(ms) {
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
}

function currentBranch() {
  const out = spawnSync("git", ["branch", "--show-current"], { encoding: "utf8" });
  return out.stdout.trim() || "main";
}

function run(args, message) {
  const result = spawnSync("gh", args, { stdio: "inherit" });
  if (result.status !== 0) {
    stopRunner();
    fail(message || `Command failed: gh ${args.join(" ")}`);
  }
}

function fail(message) {
  console.error(message);
  process.exit(1);
}
