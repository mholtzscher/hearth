import { useQuery } from "@tanstack/react-query";
import { createContext, useContext, useMemo } from "react";
import type { ReactNode } from "react";

import { useBaseUrlVersion } from "../../api/client";
import { coreRead } from "../../api/core-read";
import { fetchHouseholdSettings } from "../../api/household";

/**
 * The household's time zone, which Run times and their days use. `loading`
 * holds times back rather than show them in the wrong zone; `fallback` means
 * the settings could not be read, so times use this device's zone and say so.
 */
export type HouseholdTime =
  | { status: "loading"; zone?: undefined }
  | { status: "ready"; zone: string | undefined }
  | { status: "fallback"; zone?: undefined };

const HouseholdTimeContext = createContext<HouseholdTime | undefined>(
  undefined
);

/** Isolated renders without the app shell use the runtime's zone. */
const outsideProvider: HouseholdTime = { status: "ready", zone: undefined };

/** Reads the household settings once per server and shares them. */
export const HouseholdSettingsProvider = ({
  children,
}: {
  children: ReactNode;
}) => {
  const version = useBaseUrlVersion();
  const { data, isError: failed } = useQuery({
    queryKey: ["core", version, "household"],
    queryFn: coreRead(fetchHouseholdSettings),
  });
  const zone = data?.timezone;
  const value = useMemo((): HouseholdTime => {
    if (zone !== undefined) {
      return { status: "ready", zone };
    }
    return failed ? { status: "fallback" } : { status: "loading" };
  }, [zone, failed]);
  return (
    <HouseholdTimeContext.Provider value={value}>
      {children}
    </HouseholdTimeContext.Provider>
  );
};

/** The household's time zone as the app knows it. */
export const useHouseholdTime = (): HouseholdTime =>
  useContext(HouseholdTimeContext) ?? outsideProvider;

/** Said beside times shown in this device's zone because the household's could not be read. */
export const deviceTimeNote = "Times are in this device's time zone";
