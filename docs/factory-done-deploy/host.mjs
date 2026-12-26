// Trusted shell only. Keep the region mounted outside the plugin and its card list.
export function confirmationText({args, revision, attempt, device, expires}) {
  return [
    `Deploy ${args.repo} (${revision}) to ${args.targets}?`,
    args.build,
    `Included items  ${args.changes}`,
    `Selected item  ${args.item}`,
    `Snapshot  ${args.token}`,
    `Attempt  ${attempt}`,
    `Confirming device  ${device}`,
    `Expires  ${new Date(expires * 1000).toISOString()}`,
  ].join("\n");
}

export function mountDeploy(region, bridge, blockDeploy) {
  const doc = region.ownerDocument;
  let busy = false, held = true;
  region.setAttribute("role", "status");
  region.setAttribute("aria-live", "polite");

  function render(view) {
    held = !["idle", "applied", "closed"].includes(view?.state);
    blockDeploy(busy || held);
    region.hidden = view?.state === "idle";
    region.replaceChildren();
    if (region.hidden) return;
    const message = held ? "Result not confirmed" :
      view.state === "applied" ? "Deployment confirmed" : "Closed without deployment";
    region.append(message);
    if (view?.offer) {
      const {args, attempt} = view.offer;
      const details = doc.createElement("div");
      details.style.overflowWrap = "anywhere";
      details.textContent = [args.repo, args.targets, args.build, args.changes, attempt].join(" · ");
      region.append(details);
    }
    if (held) {
      const check = doc.createElement("button");
      check.type = "button";
      check.textContent = "Check result";
      check.disabled = busy;
      check.onclick = () => run(() => bridge.reconcile());
      region.append(check);
    }
  }

  async function run(action) {
    if (busy) return;
    busy = true;
    blockDeploy(true);
    try {
      if (action) await action();
    } finally {
      // Ignore canvas replies and refresh only from the persistent native store.
      let view;
      try { view = await bridge.status(); } catch { /* Keep the shell blocked. */ }
      busy = false;
      render(view);
    }
  }

  // A delayed push must never dismiss a newer hold. Only status() may unblock.
  bridge.onDisplay(view => {
    if (view.state === "pending" || view.state === "unavailable") render(view);
  });
  return {
    ready: run(),
    deploy(args) {
      if (!held) return run(() => bridge.deploy(args));
    },
  };
}
