import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import type { ReactNode } from "react";

import {
  listConversations,
  listStarterQuestions,
  refreshStarterQuestions as postStarterQuestionRefresh,
} from "../../api/agent";
import type { StarterQuestion } from "../../api/agent";
import { getBaseUrl, useBaseUrlVersion } from "../../api/client";
import { coreRead } from "../../api/core-read";
import { ConversationSession } from "./conversation-session";

type ConversationSummary = Awaited<
  ReturnType<typeof listConversations>
>[number];
const associationKey = (base: string, id: string) =>
  JSON.stringify(["hearth.automation", base, id]);
// Legacy conversation keys identify the sidebar tag only, never individual cards.
const artifactKey = (base: string, conversation: string, artifact: string) =>
  JSON.stringify(["hearth.automation", base, conversation, artifact]);
const withSavedAutomation = (
  row: ConversationSummary,
  base: string,
  links: Map<string, string>,
  optimistic: boolean
) => {
  if (row.automation?.automation_id || (!optimistic && !row.automation)) {
    return row;
  }
  const key = associationKey(base, row.id);
  // Only restore create-context tags; ordinary chats have no Automation.
  const id =
    links.get(key) ?? (row.automation ? localStorage.getItem(key) : null);
  return id
    ? {
        ...row,
        automation: {
          automation_id: id,
          name: row.automation?.name ?? "Automation",
        },
      }
    : row;
};

interface ConversationsValue {
  linkedAutomationId: (
    conversation: string | undefined,
    artifact: string
  ) => string | undefined;
  associateAutomation: (
    conversation: string,
    automation: string,
    artifacts: string[]
  ) => void;
  version: number;
  conversations: ConversationSummary[];
  error: Error | null;
  loading: boolean;
  refresh: () => void;
  /** Increments when the household asks for a new conversation, including from the current empty one. */
  newEpoch: number;
  startNew: () => void;
  session: (key: string, id?: string) => ConversationSession;
  /** Core's generated starter questions, or null before they load or when the read fails. */
  starterQuestions: readonly StarterQuestion[] | null;
  /** Core generates starter questions, so they can be regenerated on request. */
  starterQuestionsEnabled: boolean;
  /** The first read of starter questions has not answered yet. */
  starterQuestionsPending: boolean;
  /** Reads Core's current starter questions again. */
  refreshStarterQuestions: () => void;
  /** Asks Core to generate new starter questions now and returns them. */
  regenerateStarterQuestions: () => Promise<readonly StarterQuestion[]>;
}
class SessionRegistry {
  readonly version: number;
  private readonly sessions = new Map<string, ConversationSession>();

  constructor(version: number) {
    this.version = version;
  }

  get(key: string) {
    return this.sessions.get(key);
  }

  set(key: string, session: ConversationSession) {
    this.sessions.set(key, session);
  }

  delete(key: string) {
    this.sessions.delete(key);
  }

  remove(session: ConversationSession) {
    for (const [key, value] of this.sessions) {
      if (value === session) {
        this.sessions.delete(key);
      }
    }
  }

  disposeAll() {
    for (const session of this.sessions.values()) {
      session.dispose();
    }
  }
}

const Context = createContext<ConversationsValue | null>(null);
/** The conversations, or undefined outside the app shell (isolated stories). */
export const useOptionalConversations = () => useContext(Context);

export const useConversations = () => {
  const value = useContext(Context);
  if (!value) {
    throw new Error("Conversations are missing");
  }
  return value;
};

/** Owns browser conversations and their requests independently of the visible page. */
export const ConversationsProvider = ({
  children,
}: {
  children: ReactNode;
}) => {
  const version = useBaseUrlVersion();
  const client = useQueryClient();
  const baseUrl = getBaseUrl();
  const backendVersion = useRef(version);
  useLayoutEffect(() => {
    backendVersion.current = version;
  }, [version]);
  const isCurrent = useCallback(
    () => backendVersion.current === version && getBaseUrl() === baseUrl,
    [baseUrl, version]
  );
  const readConversations = coreRead(listConversations);
  const readStarters = coreRead(listStarterQuestions);
  const checkGeneration = () => {
    if (backendVersion.current !== version) {
      throw new DOMException("Core changed", "AbortError");
    }
  };
  const {
    data,
    error: listError,
    isFetching: loading,
    refetch,
  } = useQuery({
    queryKey: ["core", version, "conversations"],
    queryFn: (context) => {
      checkGeneration();
      return readConversations(context);
    },
  });
  const error = loading ? null : listError;
  // Read at mount so generated questions are usually ready before history loads.
  const {
    data: starterData,
    isPending: starterQuestionsPending,
    refetch: reloadStarterQuestions,
  } = useQuery({
    queryKey: ["core", version, "starters"],
    queryFn: (context) => {
      checkGeneration();
      return readStarters(context);
    },
  });
  const starterQuestions = starterData?.questions ?? null;
  const starterQuestionsEnabled = starterData?.enabled ?? false;
  const regenerateStarterQuestions = useCallback(async () => {
    if (!isCurrent()) {
      return [];
    }
    try {
      const next = await postStarterQuestionRefresh();
      const key = ["core", version, "starters"] as const;
      await client.cancelQueries({ queryKey: key });
      if (!isCurrent()) {
        return [];
      }
      client.setQueryData(key, next);
      return next.questions;
    } catch (error_) {
      if (!isCurrent()) {
        return [];
      }
      throw error_;
    }
  }, [client, isCurrent, version]);
  const refreshStarterQuestions = useCallback(() => {
    if (isCurrent()) {
      void reloadStarterQuestions({ cancelRefetch: false });
    }
  }, [isCurrent, reloadStarterQuestions]);
  const refreshAfterTurn = useCallback(async () => {
    // Invalidation alone would reuse an in-flight initial list from before the turn.
    const queryKey = ["core", version, "conversations"] as const;
    await client.cancelQueries({ queryKey });
    if (isCurrent()) {
      await client.invalidateQueries({ queryKey });
    }
  }, [client, isCurrent, version]);
  const [newEpoch, setNewEpoch] = useState(0);
  const [created, setCreated] = useState<{
    version: number;
    items: ConversationSummary[];
  }>({ version, items: [] });
  const sessions = useMemo(() => new SessionRegistry(version), [version]);
  useEffect(
    () => () => {
      sessions.disposeAll();
    },
    [sessions]
  );
  const session = useCallback(
    (key: string, id?: string) => {
      let value = sessions.get(key);
      if (!value) {
        value = new ConversationSession(
          key,
          id,
          (current, prompt) => {
            const createdId = current.getSnapshot().id;
            if (!createdId) {
              throw new Error("Created conversation is missing its id");
            }
            // The creating page and the canonical URL must share the same live owner.
            sessions.delete(current.key);
            const owner = sessions.get(createdId) ?? current;
            sessions.set(createdId, owner);
            const now = new Date().toISOString();
            setCreated((previous) => ({
              version,
              items: [
                {
                  id: createdId,
                  preview: prompt,
                  created_at: now,
                  last_message_at: now,
                  message_count: 1,
                },
                ...(previous.version === version ? previous.items : []),
              ],
            }));
            return owner;
          },
          () => {
            void refreshAfterTurn();
          },
          (unused) => {
            sessions.remove(unused);
          }
        );
        sessions.set(key, value);
      }
      return value;
    },
    [sessions, refreshAfterTurn, version]
  );
  const [links, setLinks] = useState(new Map<string, string>());
  const linkedAutomationId = useCallback(
    (conversation: string | undefined, artifact: string) => {
      if (!conversation) {
        return;
      }
      const key = artifactKey(baseUrl, conversation, artifact);
      return links.get(key) ?? localStorage.getItem(key) ?? undefined;
    },
    [baseUrl, links]
  );
  const associateAutomation = useCallback(
    (conversation: string, automation: string, artifacts: string[]) => {
      const keys = [
        associationKey(baseUrl, conversation),
        ...artifacts.map((id) => artifactKey(baseUrl, conversation, id)),
      ];
      setLinks((previous) => {
        const next = new Map(previous);
        for (const key of keys) {
          next.set(key, automation);
        }
        return next;
      });
      try {
        for (const key of keys) {
          localStorage.setItem(key, automation);
        }
      } catch {
        // Storage can be full. Keep the live association for this session.
      }
    },
    [baseUrl]
  );
  // A just-created conversation is navigable before its first server list refresh.
  const conversations = useMemo(() => {
    const known = new Set((data ?? []).map((item) => item.id));
    return [
      ...(created.version === version
        ? created.items.filter((item) => !known.has(item.id))
        : []),
      ...(data ?? []),
    ].map((row) =>
      withSavedAutomation(row, baseUrl, links, !known.has(row.id))
    );
  }, [created, data, version, baseUrl, links]);
  const serverIds = new Set((data ?? []).map((item) => item.id));
  if (data && created.version === version) {
    const items = created.items.filter((item) => !serverIds.has(item.id));
    if (items.length !== created.items.length) {
      setCreated({ version, items });
    }
  }
  const startNew = useCallback(() => setNewEpoch((epoch) => epoch + 1), []);
  const value = useMemo(
    () => ({
      version,
      associateAutomation,
      linkedAutomationId,
      conversations,
      error,
      loading,
      refresh: () => {
        void refetch({ cancelRefetch: false });
      },
      newEpoch,
      startNew,
      session,
      starterQuestions,
      starterQuestionsEnabled,
      starterQuestionsPending,
      refreshStarterQuestions,
      regenerateStarterQuestions,
    }),
    [
      version,
      associateAutomation,
      linkedAutomationId,
      conversations,
      error,
      loading,
      refetch,
      newEpoch,
      startNew,
      session,
      starterQuestions,
      starterQuestionsEnabled,
      starterQuestionsPending,
      refreshStarterQuestions,
      regenerateStarterQuestions,
    ]
  );
  return <Context.Provider value={value}>{children}</Context.Provider>;
};

/** Only the page subscription follows routes. Its session and requests live above them. */
export const useConversationSession = (id?: string, newKey?: string) => {
  const { session, newEpoch } = useConversations();
  // Keep a pending/failed creation recoverable from Home. Successful creation removes its Home key.
  const key = id ?? newKey ?? `new:${newEpoch}`;
  const current = useMemo(() => session(key, id), [session, key, id]);
  const state = useSyncExternalStore(current.subscribe, current.getSnapshot);
  useEffect(() => {
    void current.load();
  }, [current]);
  return { session: current, ...state };
};
