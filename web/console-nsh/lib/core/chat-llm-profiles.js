const EVALUATE_ONLY_PROVIDERS = new Set(["typesafe"]);

// The Console protocol reserves "default" for the configured automatic route.
export const DEFAULT_CHAT_LLM_PROFILE = "default";

function text(value) {
  return String(value || "").trim();
}

export function normalizeChatLLMProfileMetadata(raw) {
  return {
    inferenceProvider: text(raw?.inference_provider || raw?.inferenceProvider),
    modelName: text(raw?.model || raw?.model_name || raw?.modelName),
  };
}

export function normalizeChatLLMProfiles(rawItems) {
  if (!Array.isArray(rawItems)) {
    return [];
  }
  const seen = new Set();
  const profiles = [];
  for (const raw of rawItems) {
    const name = text(raw?.name);
    if (!name || seen.has(name)) {
      continue;
    }
    seen.add(name);
    const metadata = normalizeChatLLMProfileMetadata(raw);
    // Evaluate-only profiles (TypeSafe, decision models) serve the decision route and cannot run a chat.
    if (raw?.evaluate_only === true || EVALUATE_ONLY_PROVIDERS.has(metadata.inferenceProvider.toLowerCase())) {
      continue;
    }
    profiles.push({
      name,
      ...metadata,
    });
  }
  return profiles.sort((a, b) => a.name.localeCompare(b.name));
}

// Keep command handling in step with consoleTaskLLMProfile in the daemon.
function usesModelProfile(task) {
  const [word = "", ...args] = text(task?.task).toLowerCase().split(/\s+/u);
  const command = word.split("@")[0];
  const hasFiles = Array.isArray(task?.file_references) && task.file_references.length > 0;
  switch (command) {
    case "/clear":
    case "/reset":
      return false;
    case "/help":
    case "/models":
    case "/skills":
    case "/workspace":
    case "/stop":
      return hasFiles;
    case "/ctx":
      return hasFiles || (args.length === 1 && args[0] === "compact");
    case "/init":
      return text(task?.result?.final?.output).split("\n", 1)[0] !== "--- AGENTS.md ---";
    default:
      return true;
  }
}

export function lastUsedChatLLMProfile(rawTasks, savedProfile = "") {
  if (!Array.isArray(rawTasks)) {
    return text(savedProfile);
  }
  let latestTask = null;
  let latestCreatedAt = 0;
  for (const task of rawTasks) {
    const id = text(task?.id);
    // Match the daemon's soloRecordID: thread cards and summaries are not model turns.
    if (id.startsWith("solothread_") || id.startsWith("solosummary_") ||
        text(task?.steer_target_task_id) || task?.steer_rejected === true ||
        task?.result?.steer_reply_status === "not_queued" || !usesModelProfile(task)) {
      continue;
    }
    const parsedCreatedAt = Date.parse(text(task?.created_at));
    const createdAt = Number.isFinite(parsedCreatedAt) ? parsedCreatedAt : 0;
    if (latestTask === null || createdAt >= latestCreatedAt) {
      latestTask = task;
      latestCreatedAt = createdAt;
    }
  }
  return latestTask === null ? text(savedProfile) : text(latestTask.llm_profile);
}

export function historyChatLLMProfile(history) {
  // The server's choice covers the entire current generation, including an explicit Default.
  if (typeof history?.current_llm_profile === "string") return text(history.current_llm_profile);
  return lastUsedChatLLMProfile(history?.items, history?.last_llm_profile);
}

export function resolveAvailableChatLLMProfile(rawProfile, profiles, catalogReady = Array.isArray(profiles)) {
  const profile = text(rawProfile);
  if (!profile || profile === DEFAULT_CHAT_LLM_PROFILE || (Array.isArray(profiles) && profiles.some((item) => text(item?.name) === profile))) {
    return profile;
  }
  return catalogReady ? DEFAULT_CHAT_LLM_PROFILE : undefined;
}
