export type ReadFailureKind = "network" | "invalid-response";

class ReadFailureError extends Error {
  readonly kind: ReadFailureKind;

  constructor(kind: ReadFailureKind, message: string, cause: unknown) {
    super(message, { cause });
    this.name = "ReadFailureError";
    this.kind = kind;
  }
}

export { ReadFailureError as ReadFailure };
