import { useEffect, useState } from "react";
import { Link, useRouteError } from "react-router-dom";

import { Button } from "../components/button.tsx";

const chunkFailure =
  /failed to fetch dynamically imported module|error loading dynamically imported module|importing a module script failed|loading (?:css )?chunk .* failed/iu;

const moduleEntry = (shell: Document) => {
  const src = shell
    .querySelector('script[type="module"][src]')
    ?.getAttribute("src")
    ?.trim();
  if (!src) {
    return;
  }
  const url = new URL(src, document.baseURI);
  if (
    url.origin === window.location.origin &&
    url.pathname.startsWith("/assets/") &&
    url.pathname.endsWith(".js")
  ) {
    return url.href;
  }
};

const hasNewEntry = async (signal: AbortSignal) => {
  try {
    const current = moduleEntry(document);
    if (!current) {
      return false;
    }
    const response = await fetch("/", {
      cache: "no-cache",
      mode: "same-origin",
      signal,
    });
    if (
      !response.ok ||
      !response.headers.get("content-type")?.startsWith("text/html")
    ) {
      return false;
    }
    const shell = new DOMParser().parseFromString(
      await response.text(),
      "text/html"
    );
    const fresh = moduleEntry(shell);
    return fresh !== undefined && fresh !== current;
  } catch {
    // An unavailable or invalid shell cannot establish that a reload will help.
    return false;
  }
};

const Recovery = ({
  title,
  reload = false,
}: {
  title: string;
  reload?: boolean;
}) => (
  <div className="max-tablet:p-5 mx-auto w-full max-w-[1440px] overflow-auto p-7">
    <div role="alert">
      <h1 className="text-headline">{title}</h1>
      {reload && (
        <p className="text-body mt-2">
          Try reloading Hearth. You may lose unsaved changes.
        </p>
      )}
    </div>
    <div className="mt-5 flex flex-wrap gap-2">
      <Button
        render={<Link to="/" />}
        size="touch"
        variant={reload ? "outline" : "default"}
      >
        Go home
      </Button>
      {reload && (
        <Button size="touch" onClick={() => window.location.reload()}>
          Reload Hearth
        </Button>
      )}
    </div>
  </div>
);

export const PageNotFound = () => <Recovery title="Page not found" />;

export const PageFailure = () => {
  const error = useRouteError();
  const chunk =
    error instanceof Error &&
    (error.name === "ChunkLoadError" || chunkFailure.test(error.message));
  const [stale, setStale] = useState<{ error: unknown }>();
  useEffect(() => {
    if (chunk) {
      return;
    }
    const controller = new AbortController();
    const checkEntry = async () => {
      const changed = await hasNewEntry(controller.signal);
      if (changed && !controller.signal.aborted) {
        setStale({ error });
      }
    };
    void checkEntry();
    return () => controller.abort();
  }, [chunk, error]);
  return chunk || (stale && stale.error === error) ? (
    <Recovery title="Could not load this page" reload />
  ) : (
    <Recovery title="Could not display this page" />
  );
};

export const ShellFailure = () => (
  <main className="bg-background text-foreground h-dvh overflow-auto">
    <Recovery title="Could not open Hearth" reload />
  </main>
);
