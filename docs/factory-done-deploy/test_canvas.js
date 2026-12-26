// Exercise the actual patched inline controls without a browser or external DOM package.
const assert = require("node:assert/strict");
const html = require("node:fs").readFileSync(process.argv[2], "utf8");
for (const [, script] of html.matchAll(/<script>([\s\S]*?)<\/script>/g)) new Function(script);
assert.match(html, /@media\(max-width:600px\).*rollout button.*min-height:44px/);
assert.match(html, /\.rollout,\.deploy-filter.*flex-wrap:wrap.*overflow-wrap:anywhere/);
assert.match(html, /\.item\[data-folder="done"\]\[hidden\]\{display:none/);
class Element {
  constructor(tag) { this.tag = tag; this.dataset = {}; this.children = []; }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren() { this.children = []; }
  querySelector(selector) {
    return this.children.find(c => "." + c.className === selector);
  }
  set innerHTML(value) { this.firstChild = new Element("input"); }
}
const stage = new Element();
stage.append({className:"head", after: node => stage.append(node)});
const cards = ["FT277", "FT276", "legacy", "docs"].map(id => {
  const card = new Element();
  card.dataset.id = id;
  card.closest = () => stage;
  return card;
});
const document = {createElement: tag => new Element(tag)};
const $ = () => ({querySelectorAll: () => cards});
const can = () => true, isBg = () => false;
let busy = "", clicked;
const ask = (name, args) => { clicked = [name, args]; };
const source = html.slice(html.indexOf("  let readyOnly"), html.indexOf("  function decorate(repo)"));
const {draw, lost} = eval(source + "\n({draw:doneControls,lost:trackDeploy})");
const args = {repo:"demo/app", build:"demo", changes:"FT277, FT276", token:"first"};
const ready = {state:"ready", args, evidence:"<b>data</b>"};
const repo = {repo:args.repo, rev:1, rollouts:{FT277:ready, FT276:ready, docs:{state:"none"}}};
const row = i => cards[i].children[0].children;
draw(repo);
assert.equal(row(2)[0].disabled, true);
assert.equal(row(3)[0], "No deployment needed");
assert.equal(row(0)[1].children[1], ready.evidence);
row(0)[0].onclick();
assert.deepEqual(clicked, ["deploy", args]);
const filter = stage.querySelector(".deploy-filter").firstChild;
filter.checked = true;
filter.onchange();
assert.deepEqual(cards.map(c => c.hidden), [false,false,true,true]);
const replacement = {...repo, rollouts:{FT277:{state:"blocked", reason:"Expired"}}};
draw(replacement);
filter.checked = false;
filter.onchange();
assert.equal(row(0)[1], "Expired");
filter.checked = true;
filter.onchange();
assert.equal(cards[0].hidden, true);
draw(repo);
lost(args);
for (const view of [{state:"pending"}, {}, {state:"none", confirmed:"other"}, ready]) {
  draw({...repo, rollouts:{FT277:view, FT276:view}});
  for (const i of [0, 1]) {
    assert.equal(cards[i].hidden, false);
    assert.equal(row(i)[0].disabled, true);
    assert.equal(row(i)[1], "Result not confirmed");
  }
}
const success = {state:"none", outcome:true, confirmed:args.token};
draw({...repo, rollouts:{FT277:success, FT276:success}});
for (const i of [0, 1]) {
  assert.equal(cards[i].hidden, false);
  assert.equal(row(i)[0], "No deployment needed");
}
draw({...repo, rollouts:{FT277:{...success, until:1}}});
assert.equal(row(0)[0].disabled, true);
assert.equal(row(0)[1], "Refresh target readings");
draw(repo);
assert.equal(row(0)[0].disabled, false);
console.log("Done interaction and compact CSS checks passed");
