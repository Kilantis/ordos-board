/** Server-side read markers, updated only by an explicit user action. */
import { write } from "./http";

/** Say that every notification about an intent has been read. */
export async function markThreadRead(intent: string): Promise<void> {
  await write(
    "POST",
    `/intents/${encodeURIComponent(intent)}/notifications:markRead`,
  );
}

/** Mark the current comments of a topic as read for the caller. */
export async function markTopicRead(topic: string): Promise<void> {
  await write("POST", `/topics/${encodeURIComponent(topic)}/comments:markRead`);
}
