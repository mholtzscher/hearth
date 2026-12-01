export const choiceWords = (choice: string): string =>
  choice.charAt(0).toUpperCase() + choice.slice(1);

export const choicesOf = (support: unknown): string[] => {
  const choices = (support as { state?: { choices?: unknown } } | undefined)
    ?.state?.choices;
  return Array.isArray(choices)
    ? choices.filter((choice): choice is string => typeof choice === "string")
    : [];
};
