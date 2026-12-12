import type { DeviceFactFamily } from "../../api/device-facts.ts";
import { Button } from "../../components/button.tsx";
import { Input } from "../../components/input.tsx";
import { Label } from "../../components/label.tsx";
import { NativeSelect } from "../../components/native-select.tsx";
import { SegmentedControl } from "../../components/segmented-control.tsx";

const ROW_CAP_OPTIONS = [25, 50, 100, 250] as const;

export type FamilyFilter = "all" | DeviceFactFamily;
export type DispositionFilter = "all" | "applied" | "unchanged";

const FAMILY_OPTIONS: { value: FamilyFilter; label: string }[] = [
  { value: "all", label: "All" },
  { value: "observation", label: "Observations" },
  { value: "entity-event", label: "Entity events" },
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
  const dispositionDisabled = familyFilter === "entity-event";

  return (
    <div className="mt-4 flex flex-wrap items-end gap-x-5 gap-y-3">
      <div>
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
      <div>
        <span
          id="device-facts-disposition-label"
          className="text-muted-foreground text-label block"
        >
          Disposition (observations only)
        </span>
        <div className="mt-0.5">
          <SegmentedControl
            label="Disposition (observations only)"
            value={dispositionFilter}
            onValueChange={onDispositionChange}
            options={DISPOSITION_OPTIONS}
            disabled={dispositionDisabled}
          />
        </div>
      </div>
      <div className="min-w-[16rem] flex-1">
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
          placeholder="entity, device, fact/source id, event name…"
          value={textFilter}
          onChange={(event) => onTextChange(event.target.value)}
        />
      </div>
      <div>
        <Label
          htmlFor="device-facts-cap"
          className="text-muted-foreground text-label"
        >
          Row cap
        </Label>
        <NativeSelect
          id="device-facts-cap"
          className="mt-0.5"
          value={rowCap}
          onChange={(event) => onRowCapChange(Number(event.target.value))}
        >
          {ROW_CAP_OPTIONS.map((cap) => (
            <option key={cap} value={cap}>
              {cap}
            </option>
          ))}
        </NativeSelect>
      </div>
      {filtersActive && (
        <Button size="default" variant="outline" onClick={onClear}>
          Clear filters
        </Button>
      )}
    </div>
  );
};
