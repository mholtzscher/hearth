import {
  ActionBarPrimitive,
  AuiIf,
  groupPartByType,
  MessagePrimitive,
  ThreadPrimitive,
  useAuiState,
  useThreadViewport,
} from "@assistant-ui/react";
import type {
  DataMessagePartProps,
  ToolCallMessagePartProps,
} from "@assistant-ui/react";
import { MarkdownTextPrimitive } from "@assistant-ui/react-markdown";
import {
  ArrowRightIcon,
  CheckIcon,
  ChevronRightIcon,
  CircleDashedIcon,
  CopyIcon,
  HouseIcon,
  PanelsTopLeftIcon,
} from "lucide-react";
import {
  addTransitionType,
  createContext,
  startTransition,
  useContext,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  ViewTransition,
} from "react";
import type { ReactNode } from "react";
import remarkGfm from "remark-gfm";

import { automationContextSchema, viewContextSchema } from "../../api/agent";
import { Button } from "../../components/button";
import { Card } from "../../components/card";
import { StatusNotice } from "../../components/notice";
import { TravelingView } from "../../lib/canvas-travel";
import { cn } from "../../lib/utils";
import { readAutomationDocument } from "../automations/document";
import { readDefinition } from "../views/catalog/compatibility";
import {
  PLACEHOLDER_CARD_COUNT,
  PlaceholderMotion,
  ViewRenderer,
} from "../views/renderer/view-renderer";
import {
  ArrivalProvider,
  arriveClass,
  ReplyArrival,
  resolveClass,
  useBlockArrival,
  useMessageArrival,
  useReplyArrival,
} from "./arrival";
import {
  artifactAction,
  artifactFrame,
  artifactHeader,
  artifactIcon,
  artifactSummary,
  artifactTitle,
} from "./artifact-styles";
import { AutomationArtifactPreview } from "./automation-artifact-preview";
import { QuestionCard } from "./question-card";
import type { PresentedArtifact } from "./runtime";

interface ArtifactDisplay {
  select: (item: PresentedArtifact) => void;
  openId: string | null;
  visible: boolean;
}
const ArtifactContext = createContext<ArtifactDisplay>({
  select: () => null,
  openId: null,
  visible: true,
});
const toolGroups = groupPartByType({ "tool-call": ["group-tools"] });
const markdownPlugins = [remarkGfm];
// Markdown output is authored by the renderer, so its semantic elements are styled here.
const markdownContainerProps = {
  "data-slot": "message-markdown",
  className:
    "min-w-0 max-w-[720px] overflow-x-auto text-pretty proportional-nums [&_:is(p,ul,ol,blockquote)]:max-w-[32em] [&_:is(p,ul,ol,blockquote,pre,table)]:my-3 [&>*:first-child]:mt-0 [&>*:last-child]:mb-0 [&_ul]:list-disc [&_ol]:list-decimal [&_:is(ul,ol)]:ps-6 [&_li]:my-1 [&_li>p]:my-1 [&_:is(h1,h2,h3,h4,h5,h6)]:mt-6 [&_:is(h1,h2,h3,h4,h5,h6)]:mb-2 [&_:is(h1,h2,h3,h4,h5,h6)]:text-title [&_:is(h1,h2,h3,h4,h5,h6)]:text-foreground [&_a]:text-link [&_a]:underline [&_a]:underline-offset-[3px] [&_strong]:font-semibold [&_strong]:text-foreground [&_:not(pre)>code]:rounded-xs [&_:not(pre)>code]:border [&_:not(pre)>code]:border-border [&_:not(pre)>code]:bg-gray-2 [&_:not(pre)>code]:px-[5px] [&_:not(pre)>code]:py-px [&_:not(pre)>code]:[overflow-wrap:anywhere] [&_pre]:overflow-x-auto [&_pre]:rounded-card [&_pre]:border [&_pre]:border-border [&_pre]:bg-card [&_pre]:px-4 [&_pre]:py-3 [&_pre]:text-label [&_blockquote]:border-s [&_blockquote]:border-border [&_blockquote]:ps-3 [&_blockquote]:text-muted-foreground [&_table]:w-full [&_table]:border-separate [&_table]:border-spacing-0 [&_table]:rounded-card [&_table]:border [&_table]:border-border [&_table]:bg-card [&_table]:text-label [&_table]:tabular-nums [&_:is(th,td)]:px-4 [&_:is(th,td)]:py-2.5 [&_:is(th,td)]:text-start [&_:is(th,td)]:align-top [&_th]:font-semibold [&_th]:text-muted-foreground [&_tbody>tr>*]:border-t [&_tbody>tr>*]:border-border",
};
const resolvingContainerProps = {
  ...markdownContainerProps,
  "data-reduced-motion": "fade",
  className: cn(markdownContainerProps.className, resolveClass),
};

const plural = (count: number, noun: string) =>
  `${count} ${noun}${count === 1 ? "" : "s"}`;

const titleFor = (view: ReturnType<typeof readDefinition>) => {
  if (view.status === "supported") {
    return view.definition.title;
  }
  if (view.status === "partial") {
    return view.title;
  }
  return "Unavailable view";
};

/**
 * Keeps a view's readings live only while its card is within a screen of view, so long conversations do not load every view.
 * The margin lets a card switch while the reader cannot see it.
 */
const useNearScreen = () => {
  const ref = useRef<HTMLDivElement>(null);
  // The conversation scroller clips its content, so a margin around the page viewport would never reach offscreen cards.
  const root = useThreadViewport((state) => state.element.viewport);
  const [near, setNear] = useState(typeof IntersectionObserver === "undefined");
  useEffect(() => {
    if (typeof IntersectionObserver === "undefined" || !ref.current) {
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => setNear(entries.some((entry) => entry.isIntersecting)),
      { root, rootMargin: "100% 0px" }
    );
    observer.observe(ref.current);
    return () => observer.disconnect();
  }, [root]);
  return [ref, near] as const;
};

/** A card that stops loading keeps the height its readings had, so the conversation never moves under the reader. */
const ArtifactBody = ({
  definition,
  live,
}: {
  definition: unknown;
  live: boolean;
}) => {
  const ref = useRef<HTMLDivElement>(null);
  const [height, setHeight] = useState<number>();
  useEffect(() => {
    const body = ref.current;
    if (!live || !body || typeof ResizeObserver === "undefined") {
      return;
    }
    // A hidden conversation measures zero; keep the last visible height.
    const observer = new ResizeObserver(() => {
      if (body.offsetHeight > 0) {
        setHeight(body.offsetHeight);
      }
    });
    observer.observe(body);
    return () => observer.disconnect();
  }, [live]);
  return (
    <div
      ref={ref}
      data-slot="artifact-body"
      className="mt-3 min-w-0 overflow-x-auto"
      aria-live="off"
      style={live ? undefined : { minHeight: height }}
    >
      <ViewRenderer definition={definition} active={live} headingLevel={4} />
    </div>
  );
};

const ReadyArtifact = ({
  data,
  near,
  morphName,
}: {
  data: PresentedArtifact;
  near: boolean;
  morphName?: string;
}) => {
  const { select, openId, visible } = useContext(ArtifactContext);
  const arrival = useBlockArrival();
  if (data.artifact.kind === "hearth.automation") {
    return (
      <div {...arrival}>
        <AutomationArtifactPreview
          artifact={data.artifact}
          open={openId === data.artifact.artifact_id}
          active={visible && near}
          onSelect={() => select(data)}
        />
      </div>
    );
  }
  if (data.artifact.kind === "unsupported") {
    return (
      <div {...arrival}>
        <StatusNotice>
          <p>
            This artifact cannot be shown in this Hearth version. The original
            tool result is retained.
          </p>
          <details>
            <summary>Original artifact</summary>
            <pre>{JSON.stringify(data.artifact.original, null, 2)}</pre>
          </details>
        </StatusNotice>
      </div>
    );
  }
  const view = readDefinition(data.artifact.definition);
  const title = titleFor(view);
  let summary = "Needs a newer Hearth version";
  if (view.status === "partial") {
    summary = "View · Some content needs a newer Hearth version";
  }
  if (view.status === "supported") {
    const elements = Object.values(view.definition.spec.elements);
    const readings = elements.filter(
      (element) => element.type === "Metric"
    ).length;
    const charts = elements.filter(
      (element) => element.type === "TimeSeries"
    ).length;
    summary = [
      "View",
      readings ? plural(readings, "reading") : "",
      charts ? plural(charts, "chart") : "",
    ]
      .filter(Boolean)
      .join(" · ");
  }
  // The canvas already shows the open view, so its card stays compact.
  const open = openId === data.artifact.artifact_id;
  // An inline view's cards are the frame; a narrow column keeps "Open" on the title row and names the action in full.
  return (
    <Card
      data-slot="artifact-preview"
      data-kind="view"
      data-open={open || undefined}
      data-reduced-motion={arrival?.["data-reduced-motion"]}
      className={cn(
        artifactFrame,
        open
          ? "border-violet/45"
          : "mt-3 rounded-none border-0 bg-transparent p-0",
        !morphName && arrival?.className
      )}
    >
      <ViewTransition
        name={morphName}
        default="none"
        share="hearth-morph-header"
      >
        <div className={artifactHeader}>
          <span className={artifactIcon}>
            <PanelsTopLeftIcon className="size-5" aria-hidden="true" />
          </span>
          <div>
            <h3 className={artifactTitle}>{title}</h3>
            <p className={artifactSummary}>{summary}</p>
          </div>
          {open ? (
            <Button
              variant="ghost"
              size="touch"
              className={artifactAction(true, true)}
              onClick={() => select(data)}
            >
              <CheckIcon className="size-4 shrink-0" aria-hidden="true" />
              Showing in canvas
            </Button>
          ) : (
            <Button
              variant="outline"
              size="touch"
              className={artifactAction(false, true)}
              onClick={() => select(data)}
              aria-label="Open in canvas"
            >
              <span>
                Open
                <span
                  data-slot="artifact-open-detail"
                  className="@max-[440px]:hidden"
                >
                  {" "}
                  in canvas
                </span>
              </span>
              <ArrowRightIcon className="size-4 shrink-0" aria-hidden="true" />
            </Button>
          )}
        </div>
      </ViewTransition>
      {!open && (
        <TravelingView artifactId={data.artifact.artifact_id}>
          <PlaceholderMotion.Provider value={morphName}>
            <ArtifactBody
              definition={data.artifact.definition}
              live={visible && near}
            />
          </PlaceholderMotion.Provider>
        </TravelingView>
      )}
    </Card>
  );
};

/** Hold a presentation's place while the model writes it and Core checks it. */
const PendingArtifactPart = ({
  kind,
  morphName,
}: {
  kind: "view" | "automation";
  morphName?: string;
}) => {
  const arrival = useBlockArrival();
  return (
    <Card
      asChild
      className={cn(artifactFrame, arrival?.className)}
      data-reduced-motion={arrival?.["data-reduced-motion"]}
    >
      <output className="block" data-slot="pending-presentation">
        <ViewTransition
          name={morphName}
          default="none"
          share="hearth-morph-header"
        >
          <div className={artifactHeader}>
            <span className={artifactIcon}>
              <PanelsTopLeftIcon className="size-5" aria-hidden="true" />
            </span>
            <div>
              <h3 className={artifactTitle}>
                {kind === "automation"
                  ? "Preparing an Automation"
                  : "Preparing a view"}
              </h3>
              <p className={artifactSummary}>Putting it together…</p>
            </div>
          </div>
        </ViewTransition>
        <div
          className="border-border mt-4 grid min-w-0 grid-cols-2 gap-3 overflow-x-auto border-t pt-4"
          aria-hidden="true"
        >
          {Array.from({ length: PLACEHOLDER_CARD_COUNT }, (_, index) => {
            const name = `${morphName}-card-${index}`;
            return (
              <ViewTransition
                key={name}
                name={morphName ? name : undefined}
                default="none"
                share="hearth-morph-card"
              >
                <Card asChild className="animate-pending h-[157px]">
                  <span />
                </Card>
              </ViewTransition>
            );
          })}
        </div>
      </output>
    </Card>
  );
};

type ArtifactData = PresentedArtifact | { pending: "view" | "automation" };

/**
 * The stream is an external store, whose updates are synchronous. Hold the
 * visible placeholder until React can replace it in a transition. Only views
 * that actually had a visible placeholder use Morph; history stays still.
 */
const ArtifactPart = ({ data }: DataMessagePartProps<ArtifactData>) => {
  const { visible } = useContext(ArtifactContext);
  const [ref, near] = useNearScreen();
  const name = `presentation-${useId()}`;
  const pending = "pending" in data ? data.pending : undefined;
  const [appearance, setAppearance] = useState({
    waiting: pending === "view",
    morph: pending === "view",
  });
  const { waiting, morph } = appearance;
  const animate = visible && near;
  useEffect(() => {
    if (!pending && waiting) {
      startTransition(() => {
        addTransitionType("hearth-morph");
        setAppearance({ waiting: false, morph: true });
      });
    }
  }, [pending, waiting]);
  const placeholder = pending ?? (waiting && animate ? "view" : undefined);
  return (
    <div ref={ref}>
      {placeholder ? (
        <PendingArtifactPart
          kind={placeholder}
          morphName={placeholder === "view" ? name : undefined}
        />
      ) : (
        "artifact" in data && (
          <ReadyArtifact
            data={data}
            near={near}
            morphName={morph && animate ? name : undefined}
          />
        )
      )}
    </div>
  );
};

const ContextPart = ({ data }: DataMessagePartProps<unknown>) => {
  const automation = automationContextSchema.safeParse(data);
  const parsed = viewContextSchema.safeParse(data);
  const view = parsed.success ? readDefinition(parsed.data.definition) : null;
  const badge =
    "mt-1.5 flex items-start gap-2 text-label whitespace-normal text-violet-text [overflow-wrap:anywhere]";
  const icon = "mt-[2.5px] size-4 shrink-0";
  if (automation.success) {
    return (
      <p className={badge}>
        <PanelsTopLeftIcon className={icon} aria-hidden="true" />
        Selected Automation:{" "}
        {
          readAutomationDocument(automation.data.definition_json).definition
            .name
        }
      </p>
    );
  }
  return (
    <p className={badge}>
      <PanelsTopLeftIcon className={icon} aria-hidden="true" />
      {view?.status === "supported"
        ? `Selected view: ${view.definition.title}`
        : "Selected view context unavailable in this version"}
    </p>
  );
};

// Reply metadata rows share one icon column: status icon at the reply's edge, text after it, disclosure last.
const activitySummary =
  "flex min-h-7 w-fit max-w-full cursor-pointer list-none items-center gap-2 rounded-md hover:text-foreground pointer-coarse:min-h-11 [&::-webkit-details-marker]:hidden";
const activityIcon = "size-4 shrink-0";
/** Grow (DESIGN.md, Motion): a disclosure opens to its content height and closes one step faster. */
const growDisclosure =
  "details-content:h-0 details-content:overflow-clip details-content:opacity-0 details-content:transition-[height,opacity,content-visibility] details-content:transition-discrete details-content:duration-state open:details-content:h-auto open:details-content:opacity-100 open:details-content:duration-layout motion-reduce:details-content:transition-[opacity,content-visibility]";
const activityChevron = "-ms-0.5 size-3.5 shrink-0 transition-transform";

/**
 * A pending activity's dashed icon turns while its reply runs (Pending); a
 * finished one's circle shrinks away as the check draws in (Confirm).
 * History shows still icons.
 */
const ActivityIcon = ({ done }: { done: boolean }) => {
  const running = useAuiState(
    (state) => state.message.status?.type === "running"
  );
  const arriving = useReplyArrival();
  return (
    <span aria-hidden="true" className={cn(activityIcon, "grid")}>
      {(!done || arriving) && (
        <span
          data-slot="tool-pending-icon"
          data-reduced-motion="fade"
          className={cn(
            "[grid-area:1/1]",
            arriving &&
              "duration-feedback transition-[opacity,scale] motion-reduce:transition-opacity",
            done && "opacity-0 motion-safe:scale-50"
          )}
        >
          <CircleDashedIcon
            className={cn("size-4", running && !done && "animate-turn")}
          />
        </span>
      )}
      {done && (
        <CheckIcon
          data-slot="tool-complete-icon"
          data-reduced-motion={arriving ? "fade" : undefined}
          className={cn(
            "size-4 [grid-area:1/1]",
            arriving &&
              "motion-reduce:animate-fade motion-safe:[&_path]:animate-draw"
          )}
        />
      )}
    </span>
  );
};
const ToolGroup = ({
  count,
  pending,
  children,
}: {
  count: number;
  pending: number;
  children: ReactNode;
}) => {
  const arrival = useBlockArrival();
  return (
    <details
      className={cn(
        "group/tools text-label text-muted-foreground",
        growDisclosure,
        arrival?.className
      )}
      data-reduced-motion="fade"
    >
      <summary className={activitySummary}>
        <ActivityIcon done={!pending} />
        <span>
          Used {plural(count, "tool")}
          {pending ? ` · ${pending} pending or unknown` : ""}
        </span>
        <ChevronRightIcon
          className={cn(activityChevron, "group-open/tools:rotate-90")}
          aria-hidden="true"
        />
      </summary>
      <ul className="border-border ms-[7.5px] mt-1 list-none border-s ps-[15.5px]">
        {children}
      </ul>
    </details>
  );
};

const ToolPart = ({ toolName, argsText, result }: ToolCallMessagePartProps) => (
  <li>
    <details
      className={cn("group/tool", growDisclosure)}
      data-reduced-motion="fade"
    >
      <summary className={activitySummary}>
        <ActivityIcon done={result !== undefined} />
        <span className="min-w-0 [overflow-wrap:anywhere]">
          {toolName}{" "}
          {result === undefined ? "· outcome unknown or pending" : "· complete"}
        </span>
        <ChevronRightIcon
          className={cn(activityChevron, "group-open/tool:rotate-90")}
          aria-hidden="true"
        />
      </summary>
      <p className="ms-6 mt-1 mb-2 [overflow-wrap:anywhere]">{argsText}</p>
      {result !== undefined && (
        <pre className="border-border bg-card text-label ms-6 mt-1 mb-2 max-h-[180px] overflow-auto rounded-md border px-3 py-2 [overflow-wrap:anywhere] whitespace-pre-wrap">
          {String(result)}
        </pre>
      )}
    </details>
  </li>
);

const userParts = { data: { by_name: { "hearth-context": ContextPart } } };
const UserMessage = () => {
  const arriving = useMessageArrival();
  return (
    <div
      data-reduced-motion={arriving ? "fade" : undefined}
      className={cn(
        "rounded-card border-gray-3 bg-gray-2 text-body text-foreground ms-auto mt-8 w-fit max-w-[min(85%,560px)] rounded-br-xs border px-4 py-2.5 [overflow-wrap:break-word] whitespace-pre-wrap proportional-nums first:mt-4",
        arriving && arriveClass
      )}
    >
      <MessagePrimitive.Parts components={userParts} />
    </div>
  );
};

const confirmIcon =
  "[grid-area:1/1] transition-[opacity,scale,filter] duration-feedback motion-reduce:scale-100 motion-reduce:blur-none motion-reduce:transition-opacity";

const CopyResponse = () => {
  const copied = useAuiState((state) => state.message.isCopied);
  return (
    <ActionBarPrimitive.Copy asChild>
      <Button
        variant="ghost"
        size="touch"
        className="group/copy data-[copied]:text-success px-2"
        aria-label={copied ? "Response copied" : "Copy response"}
        title={copied ? "Response copied" : "Copy response"}
      >
        {/* Confirm (DESIGN.md, Motion): the copy icon shrinks out as the check grows in. */}
        <span className="grid">
          <CopyIcon
            aria-hidden="true"
            data-reduced-motion="fade"
            className={cn(
              confirmIcon,
              "group-data-[copied]/copy:scale-50 group-data-[copied]/copy:opacity-0"
            )}
          />
          <CheckIcon
            aria-hidden="true"
            data-reduced-motion="fade"
            className={cn(
              confirmIcon,
              "scale-50 opacity-0 blur-[2px] group-data-[copied]/copy:scale-100 group-data-[copied]/copy:opacity-100 group-data-[copied]/copy:blur-none"
            )}
          />
        </span>
        {copied ? "Copied" : "Copy"}
      </Button>
    </ActionBarPrimitive.Copy>
  );
};

/** Resolve (DESIGN.md, Motion): reply text that arrives fades in from a slight blur. */
const ReplyText = () => {
  const resolving = useReplyArrival();
  return (
    <MarkdownTextPrimitive
      containerProps={
        resolving ? resolvingContainerProps : markdownContainerProps
      }
      remarkPlugins={markdownPlugins}
      smooth={false}
      skipHtml
    />
  );
};

const AssistantMessage = () => {
  const arriving = useMessageArrival();
  const running = useAuiState(
    (state) => state.message.status?.type === "running"
  );
  return (
    <div
      data-reduced-motion={arriving ? "fade" : undefined}
      className={cn(
        "text-body text-gray-9 mt-6 flex flex-col gap-3 [overflow-wrap:break-word]",
        arriving && arriveClass
      )}
    >
      <div className="text-label text-foreground mb-[-4px] flex min-h-6 items-center gap-2 font-semibold">
        {/* Pending (DESIGN.md, Motion): the icon breathes while the reply runs. */}
        <HouseIcon
          data-slot="reply-icon"
          className={cn(
            "text-violet size-4 shrink-0",
            running && "animate-pending"
          )}
          aria-hidden="true"
        />
        Hearth
      </div>
      <ReplyArrival value={arriving}>
        <MessagePrimitive.GroupedParts groupBy={toolGroups} indicator="never">
          {({ part, children }) => {
            switch (part.type) {
              case "group-tools": {
                return (
                  <ToolGroup
                    count={part.indices.length}
                    pending={part.indices.length - part.counts.complete}
                  >
                    {children}
                  </ToolGroup>
                );
              }
              case "tool-call": {
                return <ToolPart {...part} />;
              }
              case "text": {
                return <ReplyText />;
              }
              case "data": {
                if (part.name === "hearth-view") {
                  return <ArtifactPart {...part} />;
                }
                if (part.name === "hearth-question") {
                  return <QuestionCard {...part} />;
                }
                return null;
              }
              default: {
                return null;
              }
            }
          }}
        </MessagePrimitive.GroupedParts>
      </ReplyArrival>
      <AuiIf
        condition={(s) =>
          s.message.parts.some(
            (part) => part.type === "text" && !!part.text.trim()
          )
        }
      >
        <ActionBarPrimitive.Root className="-ms-2 flex" hideWhenRunning>
          <CopyResponse />
        </ActionBarPrimitive.Root>
      </AuiIf>
    </div>
  );
};

export const ConversationMessages = ({
  select,
  openId,
  visible,
  threadKey,
  historyLoading,
  messageCount,
}: ArtifactDisplay & {
  /** Identifies the conversation, so a newly opened one starts quiet. */
  threadKey: string;
  /** Whether the conversation's history is still loading. */
  historyLoading: boolean;
  /** How many messages the conversation holds. */
  messageCount: number;
}) => {
  const value = useMemo(
    () => ({ select, openId, visible }),
    [openId, select, visible]
  );
  return (
    <ArtifactContext.Provider value={value}>
      <ArrivalProvider
        threadKey={threadKey}
        historyLoading={historyLoading}
        messageCount={messageCount}
      >
        <ThreadPrimitive.Messages
          components={{ UserMessage, AssistantMessage }}
        />
      </ArrivalProvider>
    </ArtifactContext.Provider>
  );
};
