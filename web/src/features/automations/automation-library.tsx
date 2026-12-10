import { WorkflowIcon } from "lucide-react";
import { Link } from "react-router-dom";

import { automationFetch } from "../../api/automation-json";
import { useBaseUrlVersion } from "../../api/client";
import { useApi } from "../../api/hooks";
import { fetchAllCollectionPages } from "../../api/pagination";
import type {
  Automation,
  AutomationHistorySummary,
  AutomationTrigger,
  Collection,
  Entity,
} from "../../api/types";
import { Button } from "../../components/button";
import { Card } from "../../components/card";
import { Notice } from "../../components/notice";
import { PageHeader } from "../../components/page-header";
import { useZonedNow } from "../../lib/local-day";
import {
  shiftDay,
  zonedClock,
  zonedDay,
  zonedDayName,
} from "../../lib/zoned-time";
import { useOptionalConversations } from "../conversation/conversations-provider";
import { useHouseholdTime } from "../household/household-settings";
import { StatusDot } from "../views/controls/status-dot";
import { useOptionalWorkspace } from "../workspace/workspace";
import { automationHistoryPath, useEntityLabels } from "./automation-requests";
import { historyRowWords } from "./history-wording";
import { automationPath } from "./paths";
import { phraseText } from "./plain-run-wording";
import type { RunTone } from "./plain-run-wording";
import { plainTrigger } from "./plain-wording";
import type { PlainFacts } from "./plain-wording";

const copy = {
  neverRan: "Hasn't run yet",
  loadFailed: "Couldn't load your Automations.",
} as const;

/** Trigger and destination names the list does not look up. */
const unnamed = (_id: string): string | undefined => undefined;

/** "today", "yesterday", or "on Sat, Nov 7", in the household's calendar. */
const dayWords = (instant: string, now: number, zone: string | undefined) => {
  const day = zonedDay(instant, zone);
  const today = zonedDay(now, zone);
  if (day === today) {
    return "today";
  }
  if (day === shiftDay(today, -1)) {
    return "yesterday";
  }
  return `on ${zonedDayName(instant, zone, day.slice(0, 4) !== today.slice(0, 4))}`;
};

/** "Ran yesterday at 10:30 PM": the latest entry's outcome and household time. */
export const latestOutcomeText = (
  summary: AutomationHistorySummary,
  now: number,
  zone: string | undefined
): string => {
  const when = `${dayWords(summary.recorded_at, now, zone)} at ${zonedClock(summary.recorded_at, zone)}`;
  if (summary.kind === "skip") {
    return `Didn't run ${when}`;
  }
  if (summary.status === "running") {
    return `Running, started ${when}`;
  }
  return `${historyRowWords(summary).outcome} ${when}`;
};

/** Terse words for a Trigger whose definition this build cannot word. */
const fallbackTriggerLine = (kind: AutomationTrigger["kind"]): string => {
  switch (kind) {
    case "cron": {
      return "On a schedule";
    }
    case "held_availability": {
      return "When its availability holds";
    }
    case "held_baseline": {
      return "When a reading stays beyond its Baseline";
    }
    default: {
      return "When a device reports";
    }
  }
};

/** When it runs, in one line: its Triggers in household words, or that only a person runs it. */
export const triggerLine = (
  triggers: readonly AutomationTrigger[],
  facts: PlainFacts,
  label: (id: string) => string | undefined
): string => {
  if (triggers.length === 0) {
    return "Only when run by hand";
  }
  return triggers
    .map((trigger, index) => {
      const phrase = plainTrigger(facts, trigger) ?? [
        fallbackTriggerLine(trigger.kind),
      ];
      const words = phraseText(phrase, label, unnamed);
      // Only the household's own opening words change case; a name keeps its own.
      if (typeof phrase[0] !== "string") {
        return words;
      }
      return index === 0
        ? words[0].toUpperCase() + words.slice(1)
        : words[0].toLowerCase() + words.slice(1);
    })
    .join(", or ");
};

const outcomeTone: Record<RunTone, string> = {
  ok: "text-muted-foreground",
  info: "text-muted-foreground",
  neutral: "text-muted-foreground",
  warn: "text-warning",
  error: "text-destructive",
};

/** The latest entry, read by this card alone; it stays quiet if the read fails. */
const LatestOutcome = ({ automationId }: { automationId: string }) => {
  const household = useHouseholdTime();
  const now = useZonedNow(household.zone);
  const { data } = useApi(`automation-latest-${automationId}`, () =>
    automationFetch<Collection<AutomationHistorySummary>>(
      automationHistoryPath(automationId, undefined, 1)
    )
  );
  // Reserved, so the card keeps its height whether or not the outcome arrives.
  if (!data || household.status === "loading") {
    return <p className="text-label mt-1 min-h-[21px]" />;
  }
  const [latest] = data.items;
  if (!latest) {
    return (
      <p className="text-label text-muted-foreground mt-1 min-h-[21px]">
        {copy.neverRan}
      </p>
    );
  }
  const words = historyRowWords(latest);
  return (
    <p className="text-label mt-1 flex min-h-[21px] items-center gap-1.5">
      <StatusDot tone={words.tone} pending={words.pending} />
      <span className={outcomeTone[words.tone]}>
        {latestOutcomeText(latest, now, household.zone)}
      </span>
    </p>
  );
};

const AutomationTile = ({
  automation,
  trigger,
}: {
  automation: Automation;
  trigger: string;
}) => {
  const { name, enabled } = automation.definition;
  return (
    <Card
      asChild
      className="hover:border-gray-5 has-[a:focus-visible]:outline-ring relative transition-colors has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-offset-3 has-[a:focus-visible]:outline-solid"
    >
      <article aria-labelledby={`automation-${automation.id}`}>
        <div className="flex items-center justify-between gap-3">
          <WorkflowIcon
            className="text-muted-foreground size-5"
            aria-hidden="true"
          />
          <span className="text-label text-muted-foreground flex items-center gap-1.5">
            <StatusDot tone={enabled ? "ok" : "neutral"} />
            {enabled ? "On" : "Off"}
          </span>
        </div>
        <h2
          id={`automation-${automation.id}`}
          className="text-label mt-3 font-medium [overflow-wrap:anywhere]"
        >
          {/* The link covers the card. */}
          <Link
            to={automationPath(automation.id)}
            className="after:rounded-card outline-none after:absolute after:inset-0"
          >
            {name}
          </Link>
        </h2>
        <p
          className="text-label text-muted-foreground mt-1 truncate"
          title={trigger}
        >
          {trigger}
        </p>
        <LatestOutcome automationId={automation.id} />
      </article>
    </Card>
  );
};

/** Empty frames at a ready card's height while the list loads. */
const LoadingCards = () => (
  <>
    {[0, 1, 2].map((slot) => (
      <Card
        key={slot}
        aria-hidden="true"
        data-slot="automation-tile-placeholder"
      >
        <div className="h-5" />
        <div className="mt-3 h-[21px]" />
        <div className="mt-1 h-[21px]" />
        <div className="mt-1 h-[21px]" />
      </Card>
    ))}
  </>
);

const triggerEntityIds = (automations: readonly Automation[]) =>
  automations.flatMap((automation) =>
    automation.definition.triggers.flatMap((trigger) =>
      trigger.kind === "cron" ? [] : [trigger.entity_id]
    )
  );

const ConnectedLibrary = () => {
  const workspace = useOptionalWorkspace();
  const conversations = useOptionalConversations();
  const list = useApi("household-automations", () =>
    fetchAllCollectionPages<Automation>("/v1/automations")
  );
  const entities = useApi("household-automation-entities", () =>
    fetchAllCollectionPages<Entity>("/v1/entities")
  );
  const automations = (list.data?.items ?? []).toSorted((a, b) =>
    a.definition.name.localeCompare(b.definition.name)
  );
  const labels = useEntityLabels(triggerEntityIds(automations));
  const facts: PlainFacts = {
    entity: (id) => entities.data?.items.find((entity) => entity.id === id),
    destinationName: unnamed,
  };
  const firstLoad = list.loading && !list.data;
  const newAutomation = () => {
    workspace?.startFresh(() => {
      conversations?.startNew();
      workspace.navigateRetainingDraft("/");
    });
  };
  return (
    <div className="max-tablet:px-5 max-tablet:pt-4 mx-auto max-w-[1440px] px-7 pt-[22px] pb-10">
      <PageHeader
        title="Automations"
        description="What Hearth does on its own, and when it last did it."
      >
        {workspace && (
          <Button variant="outline" size="touch" onClick={newAutomation}>
            New Automation
          </Button>
        )}
      </PageHeader>
      {list.error && !list.data && (
        <Notice
          role="alert"
          className="mt-0 mb-4 flex flex-wrap items-center justify-between gap-x-4 gap-y-2"
        >
          <span className="min-w-0">{copy.loadFailed}</span>
          <Button
            variant="outline"
            size="touch"
            onClick={() => {
              void list.refresh();
            }}
          >
            Try again
          </Button>
        </Notice>
      )}
      {list.data && automations.length === 0 && (
        <Card>
          <h2 className="text-label mb-1 font-medium">
            Your first Automation starts with a question.
          </h2>
          <p className="text-label text-muted-foreground mb-4">
            Tell Hearth what should happen and when, and it proposes one for you
            to save.
          </p>
          <Link className="text-link" to="/">
            Start a conversation →
          </Link>
        </Card>
      )}
      {(automations.length > 0 || firstLoad) && (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,280px),1fr))] gap-3">
          {automations.map((automation) => (
            <AutomationTile
              key={automation.id}
              automation={automation}
              trigger={triggerLine(
                automation.definition.triggers,
                facts,
                (id) => labels.get(id)
              )}
            />
          ))}
          {firstLoad && <LoadingCards />}
        </div>
      )}
      {firstLoad && <output className="sr-only">Loading Automations…</output>}
    </div>
  );
};

/** The household's Automations as cards: name, on or off, when it runs, and how it last went. */
export const AutomationLibrary = () => {
  const backendVersion = useBaseUrlVersion();
  return (
    <section className="flex-1 overflow-auto">
      <ConnectedLibrary key={backendVersion} />
    </section>
  );
};
