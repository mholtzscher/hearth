import { useCallback, useEffect, useRef, useState } from "react";
import { useBlocker, useLocation, useNavigate } from "react-router-dom";

import {
  automationPath,
  newAutomationPath,
  automationsPath,
} from "../automations/paths";

export const useNavigationGuard = (
  dirty: boolean | undefined,
  editorValid: boolean,
  saving: boolean,
  draftPath: string | null
) => {
  const [pending, setPending] = useState<(() => void) | null>(null);
  const allowNavigation = useRef(false);
  const navigate = useNavigate();
  const location = useLocation();
  const blocker = useBlocker(({ currentLocation, nextLocation }) => {
    if (allowNavigation.current) {
      allowNavigation.current = false;
      return false;
    }
    // A valid Automation draft survives switching to a conversation and back.
    if (
      draftPath &&
      editorValid &&
      !saving &&
      (nextLocation.pathname === draftPath ||
        nextLocation.pathname === "/" ||
        nextLocation.pathname.startsWith("/conversations/"))
    ) {
      return false;
    }
    return (
      (!!dirty || !editorValid || saving) &&
      currentLocation.pathname !== nextLocation.pathname
    );
  });
  const blocked = blocker.state === "blocked";
  useEffect(() => {
    if (!dirty && editorValid && !saving) {
      return;
    }
    const beforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = "";
    };
    window.addEventListener("beforeunload", beforeUnload);
    return () => window.removeEventListener("beforeunload", beforeUnload);
  }, [dirty, editorValid, saving]);

  const navigateRetainingDraft = useCallback(
    (path: string, chatOpen = false) => {
      if (location.pathname === path) {
        return;
      }
      allowNavigation.current = true;
      navigate(path, { state: chatOpen ? { chatOpen } : null });
    },
    [navigate, location.pathname]
  );
  const choose = useCallback(
    (action: () => void) => {
      if (saving) {
        return;
      }
      if (dirty || !editorValid) {
        setPending(() => action);
      } else {
        action();
      }
    },
    [dirty, editorValid, saving]
  );
  const navigateAfterAutomationSave = useCallback(
    (id: string, asNew: boolean, chatOpen = false) => {
      if (pending || blocker.state === "blocked") {
        return;
      }
      if (
        location.pathname === newAutomationPath ||
        (asNew && location.pathname.startsWith(`${automationsPath}/`))
      ) {
        // A copy saved from an Automation's page is shown on its own page.
        // An explicit source chat can be untagged in Recent.
        const source =
          chatOpen && location.pathname === newAutomationPath
            ? new URLSearchParams(location.search).get("conversation")
            : null;
        const query = source
          ? `?conversation=${encodeURIComponent(source)}`
          : "";
        navigateRetainingDraft(automationPath(id) + query, chatOpen);
      }
    },
    [
      blocker.state,
      location.pathname,
      location.search,
      navigateRetainingDraft,
      pending,
    ]
  );
  const navigateAfterDashboardSave = useCallback(
    (id: string, asNew: boolean) => {
      if (
        !asNew ||
        pending ||
        blocker.state === "blocked" ||
        !location.pathname.startsWith("/dashboards/")
      ) {
        return;
      }
      navigateRetainingDraft(`/dashboards/${encodeURIComponent(id)}`);
    },
    [blocker.state, location.pathname, navigateRetainingDraft, pending]
  );
  const proceed = useCallback(() => {
    if (blocked) {
      blocker.proceed();
    } else if (pending) {
      pending();
    }
    setPending(null);
  }, [blocked, blocker, pending]);
  const stay = useCallback(() => {
    if (blocked) {
      blocker.reset();
    }
    setPending(null);
  }, [blocked, blocker]);

  return {
    choose,
    navigateRetainingDraft,
    navigateAfterAutomationSave,
    navigateAfterDashboardSave,
    confirming: blocked || !!pending,
    proceed,
    stay,
  };
};
