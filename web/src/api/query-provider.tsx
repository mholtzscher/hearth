import { QueryClientProvider } from "@tanstack/react-query";
import { useMemo } from "react";
import type { ReactNode } from "react";

import { createHearthQueryClient } from "./query-client.ts";

export const HearthQueryProvider = ({ children }: { children: ReactNode }) => {
  const client = useMemo(() => createHearthQueryClient(), []);
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
};
