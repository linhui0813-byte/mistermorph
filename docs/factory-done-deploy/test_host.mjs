// Drive the trusted shell through real Host, Operator, journals and supervisor over private pipes.
import assert from "node:assert/strict";
import {spawn} from "node:child_process";
import {createInterface} from "node:readline";
import {once} from "node:events";
import {confirmationText, mountDeploy} from "./host.mjs";

const child = spawn("python3", ["test_recovery.py", "bridge"], {stdio: ["pipe", "pipe", "inherit"]});
const exit = once(child, "exit");
const lines = createInterface({input: child.stdout})[Symbol.asyncIterator]();
const send = data => child.stdin.write(JSON.stringify(data) + "\n");
let display, confirmations = 0, blocked, region;
async function call(action, args) {
  send({action, args});
  while (true) {
    const result = await lines.next();
    assert.ok(!result.done, "host disconnected");
    const {event, value} = JSON.parse(result.value);
    if (event === "result") return value;
    if (event === "confirm") {
      const text = confirmationText(value);
      for (const field of [...Object.values(value.args), value.attempt, value.revision]) {
        assert.ok(text.includes(field));
      }
      confirmations++;
      send(true);
    } else {
      assert.equal(event, "display");
      display(value);
      if (value.state === "pending") {
        assert.equal(region.nodes[0], "Result not confirmed");
        assert.ok(blocked);
      }
      send(true);
    }
  }
}

function mount() {
  region = {
    ownerDocument: {createElement: tag => ({tag, style: {}})},
    append(node) { this.nodes.push(node); },
    replaceChildren() { this.nodes = []; },
    setAttribute() {},
  };
  return mountDeploy(region, {
    onDisplay(fn) { display = fn; },
    status: () => call("status"),
    deploy: args => call("deploy", args),
    reconcile: () => call("reconcile"),
  }, value => { blocked = value; });
}

try {
  const args = await call("selection");
  let shell = mount();
  await shell.ready;
  assert.ok(!blocked);
  await Promise.all([shell.deploy(args), shell.deploy(args)]);
  assert.equal(region.nodes[0], "Result not confirmed");
  shell = mount(); // no cards, plugin state or previous DOM
  await shell.ready;
  assert.ok(blocked && !region.hidden);
  assert.equal(region.nodes[0], "Result not confirmed");
  assert.ok(region.nodes[1].textContent.includes(args.build));
  display({state: "applied"}); // stale push from a prior attempt
  assert.ok(blocked);
  assert.equal(region.nodes[0], "Result not confirmed");
  await shell.deploy(args);
  assert.equal(confirmations, 1);
  assert.equal(region.nodes[2].textContent, "Check result");
  await region.nodes[2].onclick();
  assert.ok(blocked);
  await call("work");
  await region.nodes[2].onclick();
  assert.equal(region.nodes[0], "Deployment confirmed");
  assert.ok(!blocked);
  console.log("Persistent host display and authenticated recovery passed");
} finally {
  child.stdin.end();
  assert.deepEqual(await exit, [0, null]);
}
