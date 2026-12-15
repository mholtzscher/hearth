import { CheckIcon, ListFilterIcon } from "lucide-react";

import type { ActivityFilter, ActivityPage } from "../../api/types";
import { Button } from "../../components/button";
import {
  Menu,
  MenuContent,
  MenuItem,
  MenuTrigger,
} from "../../components/menu";

export const filterNames = {
  all: "All runs",
  problems: "Problems",
  completed: "Completed",
  skipped: "Skipped",
  running: "Running",
} satisfies Record<ActivityFilter, string>;

const filters = Object.keys(filterNames) as ActivityFilter[];

export const ActivityMenu = ({
  filter,
  counts,
  onFilterChange,
}: {
  filter: ActivityFilter;
  counts: ActivityPage["counts"];
  onFilterChange: (filter: ActivityFilter) => void;
}) => {
  const problems = counts?.problems;
  const label =
    problems === undefined
      ? "Filter history"
      : `Filter history, ${problems} ${problems === 1 ? "problem" : "problems"}`;
  return (
    <Menu
      onAction={(value) => {
        const choice = filters.find((item) => item === value);
        if (choice) {
          onFilterChange(choice);
        }
      }}
    >
      <MenuTrigger
        render={
          <Button
            aria-label={label}
            data-filtered={filter !== "all"}
            className="text-muted-foreground max-tablet:min-h-11 max-tablet:min-w-11 data-[filtered=true]:text-violet-text data-[filtered=true]:border-violet/45 data-[filtered=true]:bg-violet-soft/65 gap-1.5 border border-transparent px-2"
            variant="ghost"
          />
        }
      >
        <ListFilterIcon aria-hidden="true" className="size-4" />
        {problems}
      </MenuTrigger>
      <MenuContent className="w-56">
        {filters.map((value) => (
          <MenuItem key={value} value={value}>
            <span className="max-tablet:min-h-8 flex w-full items-center gap-2">
              <span className="size-4">
                {filter === value && (
                  <>
                    <CheckIcon
                      aria-hidden="true"
                      className="text-violet-text size-4"
                    />
                    <span className="sr-only">Current: </span>
                  </>
                )}
              </span>
              {filterNames[value]}
              <span className="text-muted-foreground ml-auto">
                {counts?.[value]}
              </span>
            </span>
          </MenuItem>
        ))}
      </MenuContent>
    </Menu>
  );
};
