import assert from "node:assert/strict";
import test from "node:test";

import {
  lastUsedChatLLMProfile,
  normalizeChatLLMProfiles,
  resolveAvailableChatLLMProfile,
} from "./chat-llm-profiles.js";

test("normalizeChatLLMProfiles keeps valid named profiles and normalizes metadata", () => {
  assert.deepEqual(
    normalizeChatLLMProfiles([
      { name: " local ", inference_provider: " ollama ", model: " qwen3:8b " },
      { name: "cheap", inferenceProvider: "openai", modelName: "gpt-4.1-mini" },
      { name: "cheap", model: "duplicate" },
      { name: "  ", model: "ignored" },
      null,
    ]),
    [
      { name: "cheap", inferenceProvider: "openai", modelName: "gpt-4.1-mini" },
      { name: "local", inferenceProvider: "ollama", modelName: "qwen3:8b" },
    ]
  );
});

test("normalizeChatLLMProfiles returns no items when only the default route exists", () => {
  assert.deepEqual(normalizeChatLLMProfiles([]), []);
  assert.deepEqual(normalizeChatLLMProfiles(undefined), []);
});

test("lastUsedChatLLMProfile follows the newest model task in a topic", () => {
  assert.equal(
    lastUsedChatLLMProfile([
      { created_at: "2026-08-02T09:00:00Z", llm_profile: "cheap" },
      {
        created_at: "2026-08-02T11:00:00Z",
        llm_profile: "ignored-steer",
        steer_target_task_id: "task-running",
      },
      { created_at: "2026-08-02T10:00:00Z", llm_profile: "quality" },
    ]),
    "quality"
  );
});

test("lastUsedChatLLMProfile preserves an explicit return to the default route", () => {
  assert.equal(
    lastUsedChatLLMProfile([
      { created_at: "2026-08-02T09:00:00Z", llm_profile: "cheap" },
      { created_at: "2026-08-02T10:00:00Z" },
    ], "saved"),
    ""
  );
});

test("lastUsedChatLLMProfile ignores local command output and uses the saved profile until a model turn", () => {
  const help = { task: "/help", created_at: "2026-08-02T11:00:00Z" };
  const update = { task: "/update", created_at: "2026-08-02T10:00:00Z" };
  assert.equal(lastUsedChatLLMProfile([], "saved"), "saved");
  assert.equal(lastUsedChatLLMProfile([help], "saved"), "saved");
  assert.equal(lastUsedChatLLMProfile([help, update], "saved"), "");
  assert.equal(lastUsedChatLLMProfile([help, { ...update, llm_profile: "guide" }], "saved"), "guide");
});

for (const id of ["solothread_work", "solosummary_work"]) {
  test(`lastUsedChatLLMProfile skips ${id} when restoring the topic profile`, () => {
    const soloRecord = { id, task: "", created_at: "2026-08-02T11:00:00Z" };
    const modelTurn = { id: "task-real", task: "Plan the work", created_at: "2026-08-02T10:00:00Z" };
    assert.equal(lastUsedChatLLMProfile([soloRecord], "saved"), "saved");
    assert.equal(lastUsedChatLLMProfile([soloRecord, { ...modelTurn, llm_profile: "quality" }], "saved"), "quality");
    assert.equal(lastUsedChatLLMProfile([soloRecord, modelTurn], "saved"), "");
  });
}

test("resolveAvailableChatLLMProfile falls back only when a named profile is unavailable", () => {
  const profiles = normalizeChatLLMProfiles([
    { name: "cheap", model: "gpt-5-mini" },
    { name: "quality", model: "gpt-5.5" },
  ]);

  assert.equal(resolveAvailableChatLLMProfile(" quality ", profiles), "quality");
  assert.equal(resolveAvailableChatLLMProfile("deleted", profiles), "default");
  assert.equal(resolveAvailableChatLLMProfile("deleted", []), "default");
  assert.equal(resolveAvailableChatLLMProfile("deleted", profiles, false), undefined);
  assert.equal(resolveAvailableChatLLMProfile("deleted", undefined), undefined);
  assert.equal(resolveAvailableChatLLMProfile("default", undefined), "default");
  assert.equal(resolveAvailableChatLLMProfile("", undefined), "");
  assert.equal(resolveAvailableChatLLMProfile("", profiles), "");
});

test("normalizeChatLLMProfiles leaves out Evaluate-only profiles", () => {
  assert.deepEqual(
    normalizeChatLLMProfiles([
      { name: "judge", inference_provider: "typesafe", model: "jev-1.13.0" },
      { name: "luna", inference_provider: "openai", model: "gpt-6-luna", evaluate_only: true },
      { name: "cheap", inference_provider: "openai", model: "gpt-4.1-mini" },
    ]),
    [{ name: "cheap", inferenceProvider: "openai", modelName: "gpt-4.1-mini" }]
  );
});
