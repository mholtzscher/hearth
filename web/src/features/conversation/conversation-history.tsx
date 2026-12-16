import { useQuery } from "@tanstack/react-query";
import { Tooltip, TooltipContent, TooltipTrigger } from "@ui-sdk/react/tooltip";
import { SearchIcon, XIcon } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Link, useMatch } from "react-router-dom";

import { Button } from "../../components/button";
import { Input, InputClear, InputGroup } from "../../components/input";
import { useLocalDay } from "../../lib/local-day";
import { cn } from "../../lib/utils";
import { allAutomationsOptions } from "../automations/automation-queries";
import { useConversations } from "./conversations-provider";
import { groupByRecency } from "./recency";

/** Past this many conversations, a search field helps find older ones. */
const SEARCH_THRESHOLD = 12;

const label = (preview: string) => preview || "Empty conversation";

const ConversationLink = ({
  id,
  current,
  title,
  automation,
  onNavigate,
}: {
  id: string;
  current: boolean;
  title: string;
  automation?: string;
  onNavigate?: () => void;
}) => {
  const link = useRef<HTMLAnchorElement>(null);
  return (
    <Tooltip
      type="label"
      onOpenChange={(open, details) => {
        const row = link.current;
        if (open && row && row.scrollWidth <= row.clientWidth) {
          details.cancel();
        }
      }}
    >
      <TooltipTrigger
        render={
          <Link
            ref={link}
            to={`/conversations/${encodeURIComponent(id)}`}
            aria-current={current ? "page" : undefined}
            onClick={onNavigate}
            className="text-label text-muted-foreground hover:bg-gray-2 hover:text-foreground aria-[current=page]:bg-gray-3 aria-[current=page]:text-foreground block scroll-mt-7 truncate rounded-md px-3 py-2 leading-5 no-underline pointer-coarse:py-3"
          />
        }
      >
        {title}
        {automation && " "}
        {automation && (
          <span className="text-caption text-violet-text block truncate">
            {automation}
          </span>
        )}
      </TooltipTrigger>
      <TooltipContent className="border-border bg-card text-foreground text-label max-w-[min(22rem,90vw)] rounded-md border px-3 py-2 wrap-anywhere shadow-md">
        {title}
        {automation && ` ${automation}`}
      </TooltipContent>
    </Tooltip>
  );
};

export interface ConversationSearch {
  query: string;
  onQueryChange: (query: string) => void;
}

/**
 * Recent conversations, grouped under date headings. The full sidebar shows the
 * list in place; the rail opens it as a drawer with its own Close.
 */
export const ConversationHistory = ({
  id,
  open,
  search,
  onNavigate,
  onClose,
  classNames,
}: {
  id: string;
  open: boolean;
  search?: ConversationSearch;
  onNavigate?: () => void;
  onClose?: () => void;
  classNames?: { root?: string; header?: string; close?: string };
}) => {
  const { conversations, error, loading, refresh, version } =
    useConversations();
  const names = useQuery({
    ...allAutomationsOptions(version),
    enabled: conversations.some((row) => row.automation?.automation_id),
  });
  const labels = new Map(
    names.data?.items.map((item) => [item.id, item.definition.name])
  );
  const current = useMatch("/conversations/:id")?.params.id;
  const [localQuery, setLocalQuery] = useState("");
  const query = search?.query ?? localQuery;
  const list = useRef<HTMLDivElement>(null);
  const needle = query.trim().toLocaleLowerCase();
  const day = useLocalDay();
  const groups = useMemo(
    () =>
      groupByRecency(
        needle
          ? conversations.filter((conversation) =>
              label(conversation.preview).toLocaleLowerCase().includes(needle)
            )
          : conversations,
        new Date(day)
      ),
    [conversations, needle, day]
  );
  // Each search reads its results from the top.
  const previousNeedle = useRef(needle);
  useEffect(() => {
    if (previousNeedle.current === needle) {
      return;
    }
    previousNeedle.current = needle;
    if (list.current) {
      list.current.scrollTop = 0;
    }
  }, [needle]);
  // A long list can hold the open conversation below the fold; bring it into view.
  const lastReveal = useRef<{
    current?: string;
    open: boolean;
    count: number;
  }>({ open: false, count: -1 });
  useEffect(() => {
    const previous = lastReveal.current;
    if (
      previous.current === current &&
      previous.open === open &&
      previous.count === conversations.length
    ) {
      return;
    }
    lastReveal.current = { current, open, count: conversations.length };
    list.current
      ?.querySelector<HTMLElement>("a[aria-current=page]")
      ?.scrollIntoView?.({ block: "nearest" });
  });
  const searchable = conversations.length > SEARCH_THRESHOLD || query !== "";
  let notice: ReactNode = null;
  if (error) {
    notice = (
      <p className="text-label text-muted-foreground px-3" role="alert">
        Could not load conversations.{" "}
        <Button variant="link" size="touch" onClick={refresh}>
          Retry
        </Button>
      </p>
    );
  } else if (!loading && conversations.length === 0) {
    notice = (
      <p className="text-label text-muted-foreground px-3">
        Conversations you start appear here.
      </p>
    );
  } else if (needle && groups.length === 0) {
    notice = (
      <output className="text-label text-muted-foreground px-3">
        No conversations match “{query.trim()}”.
      </output>
    );
  }
  return (
    <section
      id={id}
      className={cn(
        "border-border flex min-h-0 flex-1 flex-col border-t pt-5 [--history-bg:var(--gray-0)]",
        classNames?.root
      )}
      aria-labelledby={`${id}-title`}
    >
      <div
        className={cn(
          "flex min-h-5 items-center justify-between gap-2 px-3 pb-2",
          classNames?.header
        )}
      >
        <h2
          className="text-label text-muted-foreground font-semibold"
          id={`${id}-title`}
          tabIndex={-1}
        >
          Recent
        </h2>
        {onClose && (
          <Button
            variant="ghost"
            size="icon-touch"
            type="button"
            className={classNames?.close}
            aria-label="Close recent conversations"
            onClick={onClose}
          >
            <XIcon aria-hidden="true" />
          </Button>
        )}
      </div>
      {searchable && (
        <InputGroup className="mb-2 flex min-h-11 shrink-0 items-center gap-1">
          <div className="relative min-w-0 flex-1">
            <SearchIcon
              className="text-muted-foreground pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2"
              aria-hidden="true"
            />
            <Input
              size="auto"
              className="ps-9 [&::-webkit-search-cancel-button]:appearance-none"
              type="search"
              aria-label="Search conversations"
              placeholder="Search conversations"
              value={query}
              onValueChange={search?.onQueryChange ?? setLocalQuery}
            />
          </div>
          <InputClear
            render={<Button variant="ghost" size="icon-touch" />}
            aria-label="Clear search"
          >
            <XIcon aria-hidden="true" />
          </InputClear>
        </InputGroup>
      )}
      {notice}
      {groups.length > 0 && (
        <div
          ref={list}
          className="min-h-0 flex-1 [scrollbar-width:thin] [scrollbar-color:var(--gray-5)_transparent] overflow-y-auto overscroll-contain"
        >
          {groups.map((group) => (
            <div key={group.label} className="not-first:mt-3">
              <h3 className="text-caption text-gray-7 sticky top-0 z-1 bg-[var(--history-bg)] px-3 pt-1.5 pb-1 font-medium">
                {group.label}
              </h3>
              <ul className="grid list-none grid-cols-[minmax(0,1fr)] gap-0.5">
                {group.items.map((conversation) => (
                  <li key={conversation.id}>
                    <ConversationLink
                      id={conversation.id}
                      current={current === conversation.id}
                      title={label(conversation.preview)}
                      automation={
                        labels.get(
                          conversation.automation?.automation_id ?? ""
                        ) ?? conversation.automation?.name
                      }
                      onNavigate={onNavigate}
                    />
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
      )}
    </section>
  );
};
