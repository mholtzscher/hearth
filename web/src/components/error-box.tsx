import { z } from "zod";

import { ApiError, ReadFailure } from "../api/client.ts";
import { Notice } from "./notice.tsx";

const errorText = (error: Error) => {
  if (error instanceof ApiError) {
    const title =
      typeof error.detail === "object" ? error.detail.title : undefined;
    const status = `HTTP ${error.status}`;
    return {
      heading: title ? `${error.status} ${title}` : status,
      message:
        error.message === title || error.message === status
          ? ""
          : error.message,
    };
  }
  if (error instanceof ReadFailure) {
    return { heading: "Could not load data", message: error.message };
  }
  if (error instanceof SyntaxError || error instanceof z.ZodError) {
    return {
      heading: "Could not load data",
      message: "Hearth returned an invalid response.",
    };
  }
  return { heading: error.name || "Error", message: error.message };
};

export const ErrorBox = ({ error }: { error: Error }) => {
  if (error.name === "AbortError") {
    return null;
  }
  const { heading, message } = errorText(error);
  return (
    <Notice role="alert" className="flex flex-wrap items-baseline gap-x-2">
      <span className="font-medium">{heading}</span>
      {message && <span>{message}</span>}
    </Notice>
  );
};
