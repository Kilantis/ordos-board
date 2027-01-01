/** Brainstorm and roadmap discussion API adapters. */
import { ApiFailure, read, write } from "./http";
import { comments, type Attachment } from "./api";

export interface TopicMessage {
  id: string;
  who: string;
  mine: boolean;
  automated: boolean;
  body: string;
  at: string;
  files?: Attachment[];
}

export interface Topic {
  id: string;
  title: string;
  archived: boolean;
  updated: string;
  /** How many messages the reader has not read. */
  unread: number;
  messages: TopicMessage[];
  previousComments?: string;
}

/** Reserved topic identifier for the roadmap discussion. */
const roadmapTopicID = "roadmap";
const roadmapTopicTitle = "Roadmap discussion";

interface TopicBody {
  preview?: string;
  id: string;
  title: string;
  archived: boolean;
  comments: number;
  unread: number;
  created: string;
  updatedAt: string;
}

async function topicOf(body: TopicBody, withComments = true): Promise<Topic> {
  const page = withComments
    ? await comments({ about: "topics", id: body.id })
    : undefined;
  return {
    id: body.id,
    title: body.title,
    archived: body.archived,
    updated: body.updatedAt,
    unread: body.unread,
    messages: (page?.items ?? []).map((message) => ({
      ...message,
      body: message.text,
    })),
    previousComments: page?.next,
  };
}

export interface TopicSummary {
  id: string;
  title: string;
  archived: boolean;
  updated: string;
  unread: number;
  preview: string;
}

/** Load summaries for one page; conversations are fetched only when opened. */
export async function topics(
  query: {
    cursor?: string;
    size?: number;
    search?: string;
    archived?: boolean;
  } = {},
): Promise<{ items: TopicSummary[]; next?: string }> {
  const body = await read<{ items: TopicBody[]; next?: string }>("/topics", {
    query: {
      cursor: query.cursor,
      limit: query.size ?? 20,
      search: query.search?.trim(),
      archived: query.archived ?? false,
    },
  });
  return {
    next: body.next,
    items: body.items.map((one) => ({
      id: one.id,
      title: one.title,
      archived: one.archived,
      updated: one.updatedAt,
      unread: one.unread,
      preview: one.preview ?? "",
    })),
  };
}

/** Read one brainstorm. */
export async function topic(id: string, withComments = true): Promise<Topic> {
  return topicOf(
    await read<TopicBody>(`/topics/${encodeURIComponent(id)}`),
    withComments,
  );
}

/** Rename, archive or reopen a brainstorm. */
export async function updateTopic(
  topicID: string,
  change: { title?: string; archived?: boolean },
): Promise<void> {
  const current = await read<TopicBody>(`/topics/${encodeURIComponent(topicID)}`);
  const title = change.title ?? current.title;
  if (!title.trim()) throw new Error("Give the topic a title.");
  await write("PUT", `/topics/${encodeURIComponent(topicID)}`, {
    body: {
      title: title.trim(),
      archived: change.archived ?? current.archived,
    },
  });
}

export async function replyToTopic(
  topicID: string,
  body: string,
  files?: Attachment[],
): Promise<void> {
  if (!body.trim()) throw new Error("Write a message first.");
  const attached = (files ?? [])
    .map((file) => file.id)
    .filter((id): id is string => Boolean(id));
  await write("POST", `/topics/${encodeURIComponent(topicID)}/comments`, {
    body: { text: body.trim(), files: attached },
  });
}

/** Start a brainstorm with a first message, which names it. */
export async function startBrainstorm(body: string): Promise<{ id: string }> {
  if (!body.trim()) throw new Error("Write a first message.");
  return write<TopicBody>("POST", "/topics", {
    body: { message: body.trim() },
  });
}

/** Delete a brainstorm and the conversation it held. */
export async function deleteBrainstorm(topicID: string): Promise<void> {
  await write("DELETE", `/topics/${encodeURIComponent(topicID)}`);
}

/** Find the roadmap discussion by ID, creating it if absent. */
export async function roadmapTopic(mayCreate = true): Promise<Topic> {
  try {
    return await topic(roadmapTopicID);
  } catch (thrown) {
    if (
      !mayCreate ||
      !(thrown instanceof ApiFailure) ||
      thrown.code !== "NOT_FOUND"
    )
      throw thrown;
  }
  return topicOf(
    await write<TopicBody>("POST", "/topics", {
      body: { id: roadmapTopicID, title: roadmapTopicTitle },
    }),
  );
}
