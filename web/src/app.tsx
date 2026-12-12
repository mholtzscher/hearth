import type { ComponentType } from "react";
import { Navigate, RouterProvider } from "react-router-dom";
import type { RouteObject, RouterProviderProps } from "react-router-dom";

import { HearthQueryProvider } from "./api/query-provider.tsx";
import { ConversationsProvider } from "./features/conversation/conversations-provider.tsx";
import { Canvas } from "./features/dashboards/canvas.tsx";
import { DashboardLibrary } from "./features/dashboards/dashboard-library.tsx";
import { HouseholdSettingsProvider } from "./features/household/household-settings.tsx";
import { ViewDataProvider } from "./features/views/data/provider.tsx";
import { HouseholdShell } from "./features/workspace/shell.tsx";
import { WorkspaceProvider } from "./features/workspace/workspace.tsx";
import { useVisibleViewport } from "./lib/visible-viewport.ts";
import AgentPage from "./pages/agent-page.tsx";
import {
  PageFailure,
  PageNotFound,
  ShellFailure,
} from "./pages/route-recovery.tsx";

const Shell = () => {
  useVisibleViewport();
  return (
    <HearthQueryProvider>
      <HouseholdSettingsProvider>
        <ViewDataProvider>
          <ConversationsProvider>
            <WorkspaceProvider>
              <HouseholdShell />
            </WorkspaceProvider>
          </ConversationsProvider>
        </ViewDataProvider>
      </HouseholdSettingsProvider>
    </HearthQueryProvider>
  );
};

interface PageModule {
  default: ComponentType;
}

const lazyPage = (load: () => Promise<PageModule>) => async () => {
  const { default: Component } = await load();
  return { Component };
};

export const appRoutes: RouteObject[] = [
  {
    path: "/",
    element: <Shell />,
    errorElement: <ShellFailure />,
    hydrateFallbackElement: (
      <main className="bg-background text-foreground grid h-dvh place-items-center">
        <output className="text-body">Loading page…</output>
      </main>
    ),
    children: [
      {
        errorElement: <PageFailure />,
        children: [
          { index: true, element: <AgentPage /> },
          { path: "agent", element: <Navigate to="/" replace /> },
          { path: "conversations/:id", element: <AgentPage /> },
          { path: "dashboards", element: <DashboardLibrary /> },
          { path: "dashboards/:id", element: <Canvas dashboardPage /> },
          {
            path: "automations",
            lazy: async () => {
              const { AutomationLibrary } =
                await import("./features/automations/automation-library.tsx");
              return { Component: AutomationLibrary };
            },
          },
          {
            path: "automations/:automationId",
            lazy: async () => {
              const { AutomationPage } =
                await import("./features/automations/automation-page.tsx");
              return { Component: AutomationPage };
            },
          },
          {
            id: "development",
            lazy: async () => {
              const { DevelopmentShell } =
                await import("./features/workspace/development-shell.tsx");
              return { Component: DevelopmentShell };
            },
            children: [
              {
                path: "entities",
                lazy: lazyPage(() => import("./pages/entities-page.tsx")),
              },
              {
                path: "entities/:entityId",
                lazy: lazyPage(() => import("./pages/entity-detail-page.tsx")),
              },
              {
                path: "devices/:deviceId?",
                lazy: lazyPage(() => import("./pages/devices-page.tsx")),
              },
              {
                path: "adapters",
                lazy: lazyPage(() => import("./pages/adapters-page.tsx")),
              },
              {
                path: "development/automations",
                lazy: lazyPage(() => import("./pages/automations-page.tsx")),
              },
              {
                path: "development/automations/new",
                lazy: lazyPage(
                  () => import("./pages/automation-draft-page.tsx")
                ),
              },
              {
                path: "development/automations/:automationId",
                lazy: lazyPage(
                  () => import("./pages/automation-detail-page.tsx")
                ),
              },
              {
                path: "commands",
                lazy: lazyPage(() => import("./pages/commands-page.tsx")),
              },
              {
                path: "notification-destinations",
                lazy: lazyPage(
                  () => import("./pages/notification-destinations-page.tsx")
                ),
              },
              {
                path: "notification-destinations/:destinationId",
                lazy: lazyPage(
                  () =>
                    import("./pages/notification-destination-detail-page.tsx")
                ),
              },
              {
                path: "notifications/:attemptId?",
                lazy: lazyPage(() => import("./pages/notifications-page.tsx")),
              },
              {
                path: "nats",
                lazy: lazyPage(() => import("./pages/nats-page.tsx")),
              },
              {
                path: "device-facts",
                lazy: lazyPage(() => import("./pages/device-facts-page.tsx")),
              },
            ],
          },
          { id: "not-found", path: "*", element: <PageNotFound /> },
        ],
      },
    ],
  },
];

interface AppProps {
  /** The caller creates and disposes this router. The browser uses hash routing; embedded previews use memory routing. */
  router: RouterProviderProps["router"];
}

export default function App({ router }: AppProps) {
  return <RouterProvider router={router} />;
}
