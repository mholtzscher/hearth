import { useQuery } from "@tanstack/react-query";
import { SettingsIcon } from "lucide-react";
import { useState } from "react";
import { NavLink, Outlet, useLocation, useNavigate } from "react-router-dom";
import { z } from "zod";

import { apiFetch, getBaseUrl, useBaseUrlVersion } from "../../api/client";
import { coreRead } from "../../api/core-read";
import { readyOptions } from "../../api/queries";
import { Button } from "../../components/button";
import { Input } from "../../components/input";
import { Label } from "../../components/label";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "../../components/popover";
import { Select } from "../../components/select";
import { StatusChip } from "../../components/status-chip";
import { navLinkClass } from "./sidebar";
import { useWorkspace } from "./workspace";

const NAV_ITEMS = [
  { to: "/devices", label: "Devices" },
  { to: "/entities", label: "Entities" },
  { to: "/adapters", label: "Adapters" },
  { to: "/development/automations", label: "Automations" },
  { to: "/commands", label: "Commands" },
  { to: "/notification-destinations", label: "Destinations" },
  { to: "/notifications", label: "Notifications" },
  { to: "/nats", label: "NATS" },
  { to: "/device-facts", label: "Device facts" },
];

const PAGE_OPTIONS = NAV_ITEMS.map(({ to, label }) => ({ value: to, label }));

const HealthBadges = () => {
  const version = useBaseUrlVersion();
  const health = useQuery({
    queryKey: ["core", version, "healthz"],
    queryFn: coreRead((signal) =>
      apiFetch("/healthz", { signal }, (text) =>
        z.object({ status: z.string() }).parse(JSON.parse(text))
      )
    ),
    refetchInterval: 10_000,
  });
  const ready = useQuery(readyOptions(version));
  return (
    <div className="flex items-center gap-1.5">
      <StatusChip
        label="healthz"
        status={health.error ? "unreachable" : health.data?.status || "unknown"}
      />
      <StatusChip
        label="readyz"
        status={ready.error ? "unreachable" : ready.data?.status || "unknown"}
      />
    </div>
  );
};

const EntityJump = () => {
  const [value, setValue] = useState("");
  const navigate = useNavigate();
  return (
    <Input
      aria-label="Jump to entity id"
      placeholder="Jump to entity id…"
      className="w-40 max-w-full"
      value={value}
      onChange={(e) => setValue(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === "Enter" && value.trim()) {
          navigate(`/entities/${value.trim()}`);
        }
      }}
    />
  );
};

const openApiLabel = "Open OpenAPI JSON";

/** Base URL and the OpenAPI link are set-once controls, so they live behind a
    popover instead of costing a toolbar row on every page. */
const ConnectionSettings = () => {
  const version = useBaseUrlVersion();
  const [baseUrl, setBaseUrl] = useState(getBaseUrl);
  const [lastVersion, setLastVersion] = useState(version);
  const { changeBackend } = useWorkspace();
  if (lastVersion !== version) {
    setLastVersion(version);
    setBaseUrl(getBaseUrl());
  }
  // Commit on blur/Enter so mid-typing values don't refetch every page.
  const commitBaseUrl = (value: string) => {
    changeBackend(value);
    setBaseUrl(getBaseUrl());
  };
  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button
            variant="ghost"
            size="icon"
            aria-label="Connection settings"
          />
        }
      >
        <SettingsIcon />
      </PopoverTrigger>
      <PopoverContent
        align="end"
        aria-label="Connection settings"
        className="w-80"
      >
        <div className="grid gap-1.5">
          <Label htmlFor="base-url">hearthd base URL</Label>
          <Input
            id="base-url"
            placeholder="http://127.0.0.1:8080"
            value={baseUrl}
            onChange={(e) => setBaseUrl(e.target.value)}
            onBlur={(e) => commitBaseUrl(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                commitBaseUrl((e.target as HTMLInputElement).value);
              }
            }}
          />
          <p className="text-muted-foreground text-label">
            Empty uses the same origin (the vite proxy).
          </p>
        </div>
        <Button
          variant="outline"
          size="default"
          render={
            <a
              aria-label={openApiLabel}
              href={`${baseUrl || ""}/openapi.json`}
              target="_blank"
              rel="noreferrer"
            />
          }
        >
          {openApiLabel}
        </Button>
        <HealthBadges />
      </PopoverContent>
    </Popover>
  );
};

export const DevelopmentShell = () => {
  const location = useLocation();
  const navigate = useNavigate();
  const currentPage = NAV_ITEMS.find(
    (item) =>
      location.pathname === item.to ||
      location.pathname.startsWith(`${item.to}/`)
  );
  const pageOptions =
    currentPage && location.pathname !== currentPage.to
      ? [
          {
            value: location.pathname,
            label: `${currentPage.label} detail`,
            disabled: true,
          },
          ...PAGE_OPTIONS,
        ]
      : PAGE_OPTIONS;
  return (
    <div className="flex-1 overflow-auto">
      <header className="bg-background sticky top-0 z-40 border-b">
        <div className="max-tablet:px-5 flex flex-wrap items-center gap-2 px-7 py-2">
          <nav
            aria-label="Hearth Debug"
            className="max-desktop:hidden flex flex-wrap items-center gap-1"
          >
            {NAV_ITEMS.map((item) => (
              <NavLink
                key={item.to}
                to={item.to}
                className={navLinkClass("full")}
              >
                {item.label}
              </NavLink>
            ))}
          </nav>
          <div className="desktop:hidden min-w-32 flex-1">
            <Select
              aria-label="Development page"
              value={location.pathname}
              size="touch"
              options={pageOptions}
              onValueChange={(page) => {
                if (page !== null) {
                  navigate(page);
                }
              }}
            />
          </div>
          <div className="ms-auto flex max-w-full min-w-0 items-center gap-2">
            <EntityJump />
            <ConnectionSettings />
          </div>
        </div>
      </header>
      <div className="max-tablet:px-5 max-tablet:pt-4 mx-auto max-w-[1440px] px-7 pt-[22px] pb-10">
        <Outlet />
      </div>
    </div>
  );
};
