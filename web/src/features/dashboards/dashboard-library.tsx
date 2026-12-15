import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import type { QueryFunctionContext } from "@tanstack/react-query";
import { LayoutDashboardIcon, Trash2Icon } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router-dom";

import { getBaseUrl, useBaseUrlVersion } from "../../api/client";
import { coreRead } from "../../api/core-read";
import { deleteDashboard, listDashboards } from "../../api/dashboards";
import type { DashboardSummary } from "../../api/dashboards";
import { Button } from "../../components/button";
import { Card } from "../../components/card";
import {
  DecisionDialog,
  DecisionDialogCancel,
  DecisionDialogDescription,
} from "../../components/decision-dialog";
import { Notice } from "../../components/notice";
import { PageHeader } from "../../components/page-header";
import { observationAge, useMinuteClock } from "../views/cards/observation";

const RECENT_DAYS = 7;
const DAY_MS = 24 * 60 * 60 * 1000;

/** Recent edits read as an age; older ones as a short local date. */
const updatedLabel = (updatedAt: string, now: number) => {
  const at = Date.parse(updatedAt);
  if (!Number.isFinite(at)) {
    return;
  }
  if (now - at < RECENT_DAYS * DAY_MS) {
    return observationAge(updatedAt, now, "long");
  }
  const sameYear = new Date(at).getFullYear() === new Date(now).getFullYear();
  return new Intl.DateTimeFormat(undefined, {
    month: "short",
    day: "numeric",
    year: sameYear ? undefined : "numeric",
  }).format(at);
};

const fullDate = new Intl.DateTimeFormat(undefined, {
  dateStyle: "long",
  timeStyle: "short",
});

const LibraryCard = ({
  item,
  now,
  onDelete,
}: {
  item: DashboardSummary;
  now: number;
  onDelete: () => void;
}) => {
  const updated = updatedLabel(item.updated_at, now);
  return (
    <Card
      render={<article aria-labelledby={`dashboard-${item.id}`} />}
      className="hover:border-gray-5 has-[a:focus-visible]:outline-ring relative transition-colors has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-offset-3 has-[a:focus-visible]:outline-solid"
    >
      <LayoutDashboardIcon
        className="text-muted-foreground size-5"
        aria-hidden="true"
      />
      <h2
        id={`dashboard-${item.id}`}
        className="text-label mt-3 font-medium [overflow-wrap:anywhere]"
      >
        {/* The link covers the card; Delete sits above it. */}
        <Link
          to={`/dashboards/${encodeURIComponent(item.id)}`}
          className="after:rounded-card outline-none after:absolute after:inset-0"
        >
          {item.title}
        </Link>
      </h2>
      {updated && (
        <p className="text-label text-muted-foreground mt-1">
          Updated{" "}
          <time
            dateTime={item.updated_at}
            title={fullDate.format(Date.parse(item.updated_at))}
          >
            {updated}
          </time>
        </p>
      )}
      {/* After the title in reading order; drawn level with the icon. */}
      <Button
        variant="ghost"
        size="icon-touch"
        className="absolute end-1.5 top-1.5 z-10"
        aria-label={`Delete ${item.title}`}
        onClick={onDelete}
      >
        <Trash2Icon aria-hidden="true" />
      </Button>
    </Card>
  );
};

/** Empty frames at a ready card's height while the first page loads. */
const LoadingCards = () => (
  <>
    {[0, 1, 2].map((slot) => (
      <Card key={slot} aria-hidden="true">
        <div className="h-5" />
        <div className="mt-3 h-[21px]" />
        <div className="mt-1 h-[18px]" />
      </Card>
    ))}
  </>
);

const ConnectedLibrary = () => {
  const version = useBaseUrlVersion();
  const client = useQueryClient();
  // A different tab can change the Core without advancing this tab's version.
  const [libraryUrl, setLibraryUrl] = useState(getBaseUrl);
  const { queryKey, queryFn } = useMemo(() => {
    const key = ["core", version, "dashboards", "list", libraryUrl] as const;
    return {
      queryKey: key,
      queryFn: coreRead(
        (signal, { pageParam }: QueryFunctionContext<typeof key, string>) =>
          listDashboards(pageParam, signal)
      ),
    };
  }, [libraryUrl, version]);
  const {
    data,
    error: listError,
    fetchNextPage,
    hasNextPage,
    isFetching: loading,
  } = useInfiniteQuery({
    queryKey,
    initialPageParam: "",
    queryFn,
    getNextPageParam: (page) => page.next_cursor || undefined,
  });
  const items = data?.pages.flatMap((page) => page.items) ?? [];
  const [deleteError, setDeleteError] = useState("");
  const [confirming, setConfirming] = useState<DashboardSummary | null>(null);
  const [deleting, setDeleting] = useState(false);
  const now = useMinuteClock();
  const error =
    deleteError ||
    (!loading &&
      listError &&
      (listError.message || "Could not load dashboards."));

  const reload = () => {
    setDeleteError("");
    const currentUrl = getBaseUrl();
    if (currentUrl !== libraryUrl) {
      setLibraryUrl(currentUrl);
      return;
    }
    // Infinite queries refetch every cached page. Keep all cards visible as
    // one page until the fresh first page replaces them.
    client.setQueryData<typeof data>(queryKey, (current) => {
      if (!current || current.pages.length < 2) {
        return current;
      }
      return {
        pages: [
          {
            items: current.pages.flatMap((page) => page.items),
            next_cursor: current.pages.at(-1)?.next_cursor,
          },
        ],
        pageParams: [""],
      };
    });
    return client.refetchQueries({ queryKey, type: "active" });
  };

  const remove = async (item: DashboardSummary) => {
    setDeleting(true);
    try {
      await deleteDashboard(item.id, item.revision);
    } catch (error_) {
      setDeleteError(
        error_ instanceof Error
          ? `${error_.message} Reload the library before trying again.`
          : "Could not delete dashboard."
      );
      setConfirming(null);
      setDeleting(false);
      return;
    }
    setConfirming(null);
    setDeleting(false);
    await reload();
  };

  const firstLoad = loading && items.length === 0;

  return (
    <section className="flex-1 overflow-auto">
      <div className="max-tablet:px-5 max-tablet:pt-4 mx-auto max-w-[1440px] px-7 pt-[22px] pb-10">
        <PageHeader
          title="Dashboards"
          description="Useful views, kept close and connected to your home."
        />
        {error && (
          <Notice
            role="alert"
            className="mt-0 mb-4 flex flex-wrap items-center justify-between gap-x-4 gap-y-2"
          >
            <span className="min-w-0">{error}</span>
            <Button
              variant="outline"
              size="touch"
              onClick={() => {
                reload();
              }}
            >
              Reload
            </Button>
          </Notice>
        )}
        {!(loading || error) && items.length === 0 && (
          <Card>
            <h2 className="text-label mb-1 font-medium">
              Your first dashboard starts with a question.
            </h2>
            <p className="text-label text-muted-foreground mb-4">
              Generate a view in conversation, customize it, and save it here.
            </p>
            <Link className="text-link" to="/">
              Start a conversation →
            </Link>
          </Card>
        )}
        {(items.length > 0 || firstLoad) && (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,250px),1fr))] gap-3">
            {items.map((item) => (
              <LibraryCard
                key={item.id}
                item={item}
                now={now}
                onDelete={() => setConfirming(item)}
              />
            ))}
            {firstLoad && <LoadingCards />}
          </div>
        )}
        {hasNextPage && (
          <Button
            variant="outline"
            size="touch"
            className="mt-4"
            disabled={loading}
            onClick={() => {
              setDeleteError("");
              fetchNextPage({ cancelRefetch: false });
            }}
          >
            Load more
          </Button>
        )}
        {loading && <output className="sr-only">Loading dashboards…</output>}
      </div>
      {confirming && (
        <DecisionDialog
          title="Remove this dashboard?"
          onClose={() => setConfirming(null)}
          pending={deleting}
        >
          <DecisionDialogDescription>
            {confirming.title} will be deleted. Your home data and conversation
            remain unchanged.
          </DecisionDialogDescription>
          <div className="flex flex-wrap justify-end gap-2">
            <DecisionDialogCancel
              render={
                <Button variant="outline" size="touch" disabled={deleting} />
              }
            >
              Cancel
            </DecisionDialogCancel>
            <Button
              variant="destructive"
              size="touch"
              disabled={deleting}
              onClick={() => remove(confirming)}
            >
              Delete dashboard
            </Button>
          </div>
        </DecisionDialog>
      )}
    </section>
  );
};

export const DashboardLibrary = () => {
  const backendVersion = useBaseUrlVersion();
  return <ConnectedLibrary key={backendVersion} />;
};
