import { Drawer, DrawerTrigger } from "@ui-sdk/react/drawer";
import { MenuIcon, PlusIcon } from "lucide-react";
import { useState, useSyncExternalStore } from "react";
import {
  Outlet,
  useLocation,
  useMatch,
  useMatches,
  useNavigation,
} from "react-router-dom";

import { Button } from "../../components/button";
import { cn } from "../../lib/utils";
import { useConversations } from "../conversation/conversations-provider";
import { PhoneBarSlot } from "./phone-bar-slot";
import { serverLabels } from "./server-status";
import type { ServerState } from "./server-status";
import { HouseholdSidebar } from "./sidebar";
import type { NavMode } from "./sidebar";
import { useWorkspace } from "./workspace";

const useSectionTitle = () => {
  const matches = useMatches();
  if (matches.some(({ id }) => id === "development")) {
    return "Development";
  }
  const page = matches.at(-1);
  if (page?.id === "not-found") {
    return "Page not found";
  }
  const pathname = page?.pathname;
  if (pathname?.startsWith("/dashboards")) {
    return "Dashboards";
  }
  return pathname?.startsWith("/automations") ? "Automations" : "Home";
};

/**
 * The sidebar's form: a drawer behind a top bar on phones, a 104px rail up to 980px, and full
 * width above that, except beside a canvas below 1280px, where the rail leaves
 * the view room for its cards.
 */
const useNavMode = (canvasOpen: boolean): NavMode => {
  const phone = useMediaQuery("(max-width: 720px)");
  const narrow = useMediaQuery("(max-width: 980px)");
  const crowded = useMediaQuery("(max-width: 1279px)");
  if (phone) {
    return "bar";
  }
  return narrow || (canvasOpen && crowded) ? "rail" : "full";
};

const useMediaQuery = (query: string): boolean =>
  useSyncExternalStore(
    (change) => {
      const media = window.matchMedia?.(query);
      media?.addEventListener("change", change);
      return () => media?.removeEventListener("change", change);
    },
    () => window.matchMedia?.(query).matches ?? false
  );

const PhoneNavigationBar = ({
  drawerOpen,
  server,
  title,
  onNewConversation,
  setBarSlot,
}: {
  drawerOpen: boolean;
  server: ServerState;
  /** The page name the bar shows when the page puts nothing in its slot. */
  title: string;
  onNewConversation: () => void;
  setBarSlot: (element: HTMLElement | null) => void;
}) => {
  const serverProblem = server === "not-ready" || server === "unavailable";
  return (
    <header className="border-border bg-background grid grid-cols-[44px_minmax(0,1fr)_44px] items-center gap-2 border-b px-2 py-1">
      <DrawerTrigger
        render={<Button variant="ghost" size="icon-touch" />}
        className={cn(
          "relative aria-expanded:bg-transparent",
          serverProblem &&
            "after:bg-warning after:absolute after:top-[10px] after:right-[9px] after:size-2 after:rounded-full after:shadow-[0_0_0_2px_var(--background)] after:content-['']",
          server === "unavailable" && "after:bg-destructive"
        )}
        aria-label={
          serverProblem
            ? `Open navigation, Hearth ${serverLabels[server]}`
            : "Open navigation"
        }
        aria-expanded={drawerOpen}
      >
        <MenuIcon aria-hidden="true" />
      </DrawerTrigger>
      <div className="group/phone-bar flex min-w-0 justify-center">
        <span
          data-slot="phone-bar-title"
          className="text-body text-foreground truncate font-semibold group-has-[[data-slot=phone-bar-slot]:not(:empty)]/phone-bar:hidden"
        >
          {title}
        </span>
        <div ref={setBarSlot} data-slot="phone-bar-slot" />
      </div>
      <Button
        variant="ghost"
        size="icon-touch"
        aria-label="New conversation"
        onClick={onNewConversation}
      >
        <PlusIcon className="text-violet" aria-hidden="true" />
      </Button>
    </header>
  );
};

export const HouseholdShell = () => {
  const location = useLocation();
  const navigation = useNavigation();
  const workspace = useWorkspace();
  const { startNew } = useConversations();
  const conversationId = useMatch("/conversations/:id")?.params.id;
  const [drawerOpen, setDrawerOpen] = useState(false);
  // Changing between the full sidebar and either drawer remounts the search field.
  const [historyQuery, setHistoryQuery] = useState("");
  const [server, setServer] = useState<ServerState>("checking");
  const [barSlot, setBarSlot] = useState<HTMLElement | null>(null);
  const title = useSectionTitle();
  const home = location.pathname === "/" || !!conversationId;
  const nav = useNavMode(home && !!workspace.draft);
  const routeKey = `${location.pathname}:${nav}`;
  const [lastRouteKey, setLastRouteKey] = useState(routeKey);
  if (lastRouteKey !== routeKey) {
    setLastRouteKey(routeKey);
    setDrawerOpen(false);
  }
  const newConversation = () => {
    setDrawerOpen(false);
    const open = () => {
      startNew();
      workspace.navigateRetainingDraft("/");
    };
    if (
      workspace.automationDraft &&
      workspace.editorValid &&
      !workspace.saving
    ) {
      open();
    } else {
      workspace.startFresh(open);
    }
  };
  const closeDrawer = () => setDrawerOpen(false);
  const sidebar = (
    <HouseholdSidebar
      nav={nav}
      drawerOpen={drawerOpen}
      home={home}
      historySearch={{ query: historyQuery, onQueryChange: setHistoryQuery }}
      onCloseDrawer={closeDrawer}
      onNavigate={closeDrawer}
      onNewConversation={newConversation}
      setServer={setServer}
    />
  );
  return (
    <PhoneBarSlot.Provider value={nav === "bar" ? barSlot : null}>
      <div
        className={cn(
          "shell-safe-area bg-background text-label text-foreground grid h-[var(--visible-height,100dvh)] [translate:0_var(--visible-top,0px)] grid-cols-[clamp(218px,22vw,340px)_minmax(0,1fr)]",
          nav === "rail" && "grid-cols-[104px_minmax(0,1fr)]",
          nav === "bar" &&
            "grid-cols-[minmax(0,1fr)] grid-rows-[52px_minmax(0,1fr)]"
        )}
      >
        {nav === "full" ? (
          sidebar
        ) : (
          <Drawer open={drawerOpen} onOpenChange={setDrawerOpen} side="left">
            {nav === "bar" && (
              <PhoneNavigationBar
                drawerOpen={drawerOpen}
                server={server}
                title={title}
                onNewConversation={newConversation}
                setBarSlot={setBarSlot}
              />
            )}
            {sidebar}
          </Drawer>
        )}
        <main className="flex min-h-0 min-w-0 flex-col overflow-hidden">
          <Outlet />
        </main>
        {navigation.state === "loading" && (
          <output className="bg-background text-label pointer-events-none fixed top-2 left-1/2 z-[60] -translate-x-1/2 rounded-md px-3 py-2 shadow-md">
            Loading page…
          </output>
        )}
      </div>
    </PhoneBarSlot.Provider>
  );
};
