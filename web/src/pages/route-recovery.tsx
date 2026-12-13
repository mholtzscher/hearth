import { Link, useRouteError } from "react-router-dom";

import { Button } from "../components/button.tsx";

const chunkFailure =
  /failed to fetch dynamically imported module|error loading dynamically imported module|importing a module script failed|loading (?:css )?chunk .* failed/iu;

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
      {reload && (
        <Button size="touch" onClick={() => window.location.reload()}>
          Reload Hearth
        </Button>
      )}
      <Button
        render={<Link to="/" />}
        size="touch"
        variant={reload ? "outline" : "default"}
      >
        Go home
      </Button>
    </div>
  </div>
);

export const PageNotFound = () => <Recovery title="Page not found" />;

export const PageFailure = () => {
  const error = useRouteError();
  const chunk =
    error instanceof Error &&
    (error.name === "ChunkLoadError" || chunkFailure.test(error.message));
  return chunk ? (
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
