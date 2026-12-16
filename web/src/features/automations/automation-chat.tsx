import { ExternalLinkIcon, PlusIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";

import type { QuestionAnswer } from "../../api/agent";
import type { Automation } from "../../api/types";
import { Button } from "../../components/button";
import { Card } from "../../components/card";
import {
  useConversationSession,
  useConversations,
} from "../conversation/conversations-provider";
import type { PresentedArtifact } from "../conversation/runtime";
import { SessionThread } from "../conversation/session-thread";
import { useWorkspace } from "../workspace/workspace";
import { automationPath, newAutomationPath } from "./paths";

export interface PanelQuestion {
  text: string;
  focus?: string;
  answer?: QuestionAnswer;
}
interface PanelProps {
  onConversation: (id: string | null) => void;
  automation?: Automation;
  visible: boolean;
  editing: boolean;
  question: PanelQuestion | null;
  setQuestion: (question: PanelQuestion | null) => void;
  showCanvas: () => void;
}

// Wait for the initial sidebar read, then pin this session across list refreshes.
export const AutomationChat = (props: PanelProps) => {
  const { conversations, loading } = useConversations();
  const [initial, setInitial] = useState<string | null>();
  if (initial === undefined) {
    if (!loading || conversations.length || !props.automation) {
      setInitial(
        props.automation
          ? (conversations.find(
              (row) => row.automation?.automation_id === props.automation?.id
            )?.id ?? null)
          : null
      );
    }
    return null;
  }
  return <PanelSession {...props} initial={initial} />;
};

const PanelSession = ({
  initial,
  onConversation,
  automation,
  visible,
  editing,
  question,
  setQuestion,
  showCanvas,
}: PanelProps & { initial: string | null }) => {
  const workspace = useWorkspace();
  const [id, setId] = useState(initial);
  useEffect(() => onConversation(id), [onConversation, id]);
  const [key, setKey] = useState(() => crypto.randomUUID());
  const conversation = useConversationSession(
    id ?? undefined,
    `automation:${key}`
  );
  const { session, loading, busy, needsRecovery } = conversation;
  const prompt = useRef<HTMLTextAreaElement>(null);
  const { receiveArtifact, automationContext, draftVersion, selectAutomation } =
    workspace;
  useEffect(() => {
    if (!visible || loading) {
      return;
    }
    const frame = requestAnimationFrame(() => prompt.current?.focus());
    return () => cancelAnimationFrame(frame);
  }, [visible, loading]);
  useEffect(() => {
    let editingNow = editing;
    return session.subscribeArtifacts((item, version) => {
      const { artifact } = item;
      if (
        artifact.kind !== "hearth.automation_changes" &&
        artifact.kind !== "hearth.automation"
      ) {
        return;
      }
      const target =
        artifact.kind === "hearth.automation_changes"
          ? artifact.base
          : artifact;
      if (
        target.mode === "create"
          ? !automation
          : target.automation_id === automation?.id
      ) {
        if (editingNow) {
          receiveArtifact(item, version);
        } else if (
          automation &&
          artifact.kind === "hearth.automation_changes"
        ) {
          selectAutomation(automation, () => {
            editingNow = true;
            receiveArtifact(item, version);
          });
        }
      }
    });
  }, [session, receiveArtifact, editing, automation, selectAutomation]);

  const send = async (text: string, answer?: QuestionAnswer) => {
    if (!editing && automation) {
      workspace.selectAutomation(automation, () =>
        setQuestion({ text, answer })
      );
      return;
    }
    if (automationContext) {
      await session.send(text, {
        answer,
        context: automationContext,
        draftVersion,
        onCreated: setId,
      });
    }
  };
  // A node may open a closed chat, and the first prompt may open the editor.
  // Send only after both the history and the selected draft are ready.
  useEffect(() => {
    if (
      !question ||
      !editing ||
      !automationContext ||
      loading ||
      busy ||
      needsRecovery ||
      workspace.saving
    ) {
      return;
    }
    setQuestion(null);
    void session.send(question.text, {
      context: question.focus
        ? { ...automationContext, focus: [question.focus] }
        : automationContext,
      answer: question.answer,
      draftVersion,
      onCreated: setId,
    });
  }, [
    editing,
    automationContext,
    loading,
    busy,
    needsRecovery,
    workspace.saving,
    question,
    setQuestion,
    session,
    draftVersion,
  ]);
  const select = (item: PresentedArtifact) => {
    const { artifact } = item;
    const draft = workspace.automationDraft;
    if (
      editing &&
      (draft?.origin_artifact_id === artifact.artifact_id ||
        draft?.appliedSuggestions?.includes(artifact.artifact_id))
    ) {
      showCanvas();
      return;
    }
    if (
      artifact.kind === "hearth.automation_changes" &&
      !editing &&
      automation &&
      artifact.base.mode === "replace" &&
      artifact.base.automation_id === automation.id
    ) {
      workspace.selectAutomation(automation, () => {
        receiveArtifact(item, draftVersion);
        showCanvas();
      });
      return;
    }
    workspace.selectArtifact(item, () => {
      if (artifact.kind === "unsupported") {
        return;
      }
      if (artifact.kind === "hearth.view") {
        if (!id) {
          return;
        }
        workspace.navigateRetainingDraft(
          `/conversations/${encodeURIComponent(id)}`
        );
        return;
      }
      const target =
        artifact.kind === "hearth.automation_changes"
          ? artifact.base
          : artifact;

      if (target.mode === "create" && automation) {
        workspace.navigateRetainingDraft(newAutomationPath);
      } else if (
        target.mode !== "create" &&
        target.automation_id !== automation?.id
      ) {
        workspace.navigateRetainingDraft(automationPath(target.automation_id));
      } else {
        showCanvas();
      }
    });
  };
  return (
    <Card className="bg-background border-gray-4 grid h-full min-h-0 min-w-0 grid-rows-[auto_minmax(0,1fr)] overflow-hidden p-0">
      <div className="border-border flex items-center gap-1 border-b px-4 py-3">
        <h2 className="text-body me-auto font-semibold">Hearth</h2>
        <div className="-me-2 flex items-center gap-1">
          <Button
            variant="ghost"
            size="icon-touch"
            title="New conversation about this Automation"
            aria-label="New conversation about this Automation"
            disabled={busy || !!question}
            onClick={() => {
              setId(null);
              setKey(crypto.randomUUID());
              requestAnimationFrame(() => prompt.current?.focus());
            }}
          >
            <PlusIcon aria-hidden />
          </Button>
          {id && (
            <Button
              variant="ghost"
              size="icon-touch"
              aria-label="Open conversation full-page"
              title="Open conversation full-page"
              render={<Link to={`/conversations/${encodeURIComponent(id)}`} />}
            >
              <ExternalLinkIcon aria-hidden />
            </Button>
          )}
        </div>
      </div>
      <SessionThread
        docked
        placeholder={
          automation
            ? "Ask Hearth to change this Automation…"
            : "Describe the Automation you want…"
        }
        conversation={conversation}
        send={send}
        prompt={prompt}
        select={select}
        visible={visible}
        showCanvas={showCanvas}
        closeCanvas={showCanvas}
      />
    </Card>
  );
};
