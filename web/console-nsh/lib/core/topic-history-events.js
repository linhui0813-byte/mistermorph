// The existing notifications connection also invalidates open conversations.
const listeners = new Set();

/** @param {(event: {endpointRef: string, topicID?: string, generation?: number}) => void} listener */
export function subscribeTopicHistory(listener) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function publishTopicHistoryEvent(event) {
  for (const listener of listeners) listener(event);
}
