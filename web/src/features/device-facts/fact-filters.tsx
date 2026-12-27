import type { DeviceFact } from "../../api/device-facts.ts";
import { Button } from "../../components/button.tsx";
import { Input } from "../../components/input.tsx";
import { Label } from "../../components/label.tsx";
import { SegmentedControl } from "../../components/segmented-control.tsx";
import { Select } from "../../components/select.tsx";

const ROW_CAP_OPTIONS = ["25", "50", "100", "250"].map((value) => ({
  value,
  label: value,
}));

export type FamilyFilter = "all" | DeviceFact["body"]["kind"];
export type DispositionFilter = "all" | "applied" | "unchanged";

const FAMILY_OPTIONS: { value: FamilyFilter; label: string }[] = [
  { value: "all", label: "All" },
  { value: "reading", label: "Readings" },
  { value: "event", label: "Entity events" },
];

const DISPOSITION_OPTIONS: { value: DispositionFilter; label: string }[] = [
  { value: "all", label: "All" },
  { value: "applied", label: "Applied" },
  { value: "unchanged", label: "Unchanged" },
];

interface FactFiltersProps {
  familyFilter: FamilyFilter;
  dispositionFilter: DispositionFilter;
  textFilter: string;
  rowCap: number;
  onFamilyChange: (value: FamilyFilter) => void;
  onDispositionChange: (value: DispositionFilter) => void;
  onTextChange: (value: string) => void;
  onRowCapChange: (value: number) => void;
  onClear: () => void;
}

export const FactFilters = ({
  familyFilter,
  dispositionFilter,
  textFilter,
  rowCap,
  onFamilyChange,
  onDispositionChange,
  onTextChange,
  onRowCapChange,
  onClear,
}: FactFiltersProps) => {
  const filtersActive =
    familyFilter !== "all" ||
    dispositionFilter !== "all" ||
    textFilter.trim() !== "";
  const dispositionDisabled = familyFilter === "event";

  return (
    <div className="mt-4 flex flex-wrap items-end gap-x-5 gap-y-3">
      <div className="max-w-full overflow-x-auto">
        <span
          id="device-facts-family-label"
          className="text-muted-foreground text-label block"
        >
          Family
        </span>
        <div className="mt-0.5">
          <SegmentedControl
            label="Family"
            value={familyFilter}
            onValueChange={onFamilyChange}
            options={FAMILY_OPTIONS}
          />
        </div>
      </div>
      <div className="max-w-full overflow-x-auto">
        <span
          id="device-facts-disposition-label"
          className="text-muted-foreground text-label block"
        >
          Disposition (readings only)
        </span>
        <div className="mt-0.5">
          <SegmentedControl
            label="Disposition (readings only)"
            value={dispositionFilter}
            onValueChange={onDispositionChange}
            options={DISPOSITION_OPTIONS}
            disabled={dispositionDisabled}
          />
        </div>
      </div>
      <div className="min-w-0 grow basis-64">
        <Label
          htmlFor="device-facts-text"
          className="text-muted-foreground text-label"
        >
          Filter
        </Label>
        <Input
          id="device-facts-text"
          type="search"
          className="mt-0.5"
          placeholder="entity, device, report id, event name…"
          value={textFilter}
          onChange={(event) => onTextChange(event.target.value)}
        />
      </div>
      <div className="max-w-full overflow-x-auto">
        <Label
          htmlFor="device-facts-cap"
          className="text-muted-foreground text-label"
        >
          Row cap
        </Label>
        <Select
          id="device-facts-cap"
          className="mt-0.5"
          options={ROW_CAP_OPTIONS}
          value={String(rowCap)}
          onValueChange={(cap) => {
            if (cap !== null) {
              onRowCapChange(Number(cap));
            }
          }}
        />
      </div>
      {filtersActive && (
        <Button size="default" variant="outline" onClick={onClear}>
          Clear filters
        </Button>
      )}
    </div>
  );
};
