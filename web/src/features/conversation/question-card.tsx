import type { DataMessagePartProps } from "@assistant-ui/react";
import {
  CheckIcon,
  ChevronRightIcon,
  CircleDashedIcon,
  CircleIcon,
  MessageCircleQuestionMarkIcon,
  SquareCheckIcon,
  SquareIcon,
} from "lucide-react";
import { createContext, useContext, useId, useRef, useState } from "react";
import type { KeyboardEvent, ReactNode } from "react";

import { Button } from "../../components/button";
import { Card } from "../../components/card";
import { cn } from "../../lib/utils";
import { useBlockArrival } from "./arrival";
import {
  activityChevron,
  artifactFrame,
  artifactIcon,
  artifactSummary,
  artifactTitle,
  growDisclosure,
} from "./artifact-styles";
import { answerText } from "./questions";
import type { Question, QuestionPresentation } from "./questions";

interface QuestionActions {
  /** Sends text as the person's pick for the Question asked by callId. */
  answer: (callId: string, text: string, selected: string[]) => void;
  /** Picks are refused while a turn runs or the composer cannot send. */
  disabled: boolean;
}
const QuestionContext = createContext<QuestionActions>({
  answer: () => null,
  disabled: true,
});

export const QuestionAnswers = ({
  value,
  children,
}: {
  value: QuestionActions;
  children: ReactNode;
}) => (
  <QuestionContext.Provider value={value}>{children}</QuestionContext.Provider>
);

// Every row keeps one shape across states, so answering never moves the card.
const row =
  "grid min-h-11 w-full grid-cols-[16px_minmax(0,1fr)] items-start gap-x-3 rounded-md border px-3 py-2.5 text-start";
const rowIcon = "mt-[3px] size-4 shrink-0";
const rowLabel = "text-body [overflow-wrap:anywhere]";
const rowDetail = "text-label text-muted-foreground [overflow-wrap:anywhere]";

const OptionText = ({ option }: { option: Question["options"][number] }) => (
  <span className="flex min-w-0 flex-col gap-0.5">
    <span className={rowLabel}>{option.label}</span>
    {option.description && (
      <span className={rowDetail}>{option.description}</span>
    )}
  </span>
);

/** Arrow keys, Home, and End move between a Question's options. */
const roveOptions = (event: KeyboardEvent<HTMLButtonElement>) => {
  const steps: Record<string, number> = { ArrowDown: 1, ArrowUp: -1 };
  const buttons = [
    ...(event.currentTarget
      .closest("fieldset")
      ?.querySelectorAll<HTMLButtonElement>("[data-slot=question-option]") ??
      []),
  ];
  const current = buttons.indexOf(event.currentTarget);
  let next: number | undefined;
  if (event.key in steps && current !== -1) {
    next = (current + steps[event.key] + buttons.length) % buttons.length;
  } else if (event.key === "Home") {
    next = 0;
  } else if (event.key === "End") {
    next = buttons.length - 1;
  }
  if (next !== undefined) {
    event.preventDefault();
    buttons[next]?.focus();
  }
};

const OpenOptions = ({
  data,
  labelledBy,
  picked,
  onToggle,
  onPick,
}: {
  data: QuestionPresentation;
  labelledBy: string;
  picked: string[];
  onToggle: (id: string) => void;
  onPick: (text: string, selected: string[]) => void;
}) => {
  const { disabled } = useContext(QuestionContext);
  const { question } = data;
  return (
    <fieldset aria-labelledby={labelledBy} className="mt-3 grid gap-2">
      {question.options.map((option) => {
        const on = picked.includes(option.id);
        let Icon = CircleIcon;
        if (question.multiple) {
          Icon = on ? SquareCheckIcon : SquareIcon;
        }
        return (
          <Button
            key={option.id}
            data-slot="question-option"
            variant="outline"
            size="touch"
            disabled={disabled}
            aria-pressed={question.multiple ? on : undefined}
            className={cn(
              row,
              "h-auto justify-stretch whitespace-normal",
              on && "border-violet/45 bg-violet-soft hover:bg-violet-soft"
            )}
            onKeyDown={roveOptions}
            onClick={() =>
              question.multiple
                ? onToggle(option.id)
                : onPick(option.label, [option.id])
            }
          >
            <Icon
              aria-hidden="true"
              className={cn(rowIcon, on ? "text-violet" : "text-gray-7")}
            />
            <OptionText option={option} />
          </Button>
        );
      })}
    </fieldset>
  );
};

/** A decided Question keeps every option in place and marks the pick. */
const DecidedOptions = ({
  data,
  confirm,
}: {
  data: QuestionPresentation;
  confirm: boolean;
}) => (
  <ul className="mt-3 grid list-none gap-2">
    {data.question.options.map((option) => {
      const chosen = data.selected.includes(option.id);
      const Idle = data.question.multiple ? SquareIcon : CircleIcon;
      return (
        <li
          key={option.id}
          data-slot="question-receipt"
          data-chosen={chosen || undefined}
          className={cn(
            row,
            chosen
              ? "border-violet/45 text-foreground"
              : "text-muted-foreground border-transparent"
          )}
        >
          {chosen ? (
            <CheckIcon
              aria-hidden="true"
              data-reduced-motion={confirm ? "fade" : undefined}
              className={cn(
                rowIcon,
                "text-violet",
                confirm &&
                  "motion-reduce:animate-fade motion-safe:[&_path]:animate-draw"
              )}
            />
          ) : (
            <Idle aria-hidden="true" className={cn(rowIcon, "text-gray-6")} />
          )}
          <OptionText option={option} />
          {chosen && <span className="sr-only">(your answer)</span>}
        </li>
      );
    })}
  </ul>
);

const statusText = (data: QuestionPresentation, picked: number) => {
  if (data.state === "sending") {
    return "Sending your answer…";
  }
  return data.question.multiple && picked
    ? `${picked} selected`
    : "Or type your own answer below.";
};

/**
 * A decided Question folds to its question and outcome, so a long conversation
 * keeps only the answer in view. Its options open on request.
 */
const DecidedQuestion = ({ data }: { data: QuestionPresentation }) => {
  const arrival = useBlockArrival();
  const answered = data.state === "answered";
  return (
    <Card
      asChild
      className={cn("p-0", arrival?.className)}
      data-reduced-motion={arrival?.["data-reduced-motion"]}
    >
      <details
        data-slot="question-card"
        data-state={data.state}
        className={cn("group/question", growDisclosure)}
      >
        <summary className="rounded-card grid min-h-11 cursor-pointer list-none grid-cols-[16px_minmax(0,1fr)_auto] items-center gap-x-3 px-4 py-2.5 [&::-webkit-details-marker]:hidden">
          <MessageCircleQuestionMarkIcon
            aria-hidden="true"
            className="text-violet size-4"
          />
          <span className="flex min-w-0 flex-col gap-0.5">
            <span className="text-label text-muted-foreground [overflow-wrap:anywhere]">
              {data.question.question}
            </span>
            <span
              data-slot="question-outcome"
              className={cn(
                "flex items-start gap-1.5 [overflow-wrap:anywhere]",
                answered
                  ? "text-body text-foreground"
                  : "text-label text-muted-foreground"
              )}
            >
              {answered && (
                <CheckIcon
                  aria-hidden="true"
                  className="text-violet mt-[3px] size-4 shrink-0"
                />
              )}
              {answered
                ? answerText(data.question, data.selected)
                : "Answered in your own words"}
            </span>
          </span>
          <ChevronRightIcon
            aria-hidden="true"
            className={cn(
              activityChevron,
              "text-muted-foreground group-open/question:rotate-90"
            )}
          />
        </summary>
        <div className="px-4 pb-4">
          <DecidedOptions data={data} confirm={false} />
        </div>
      </details>
    </Card>
  );
};

/**
 * A Question the agent asked: the person picks from its options or replies in
 * their own words. Picking one answer sends it; a Question that allows several
 * gathers checks and sends on Send.
 */
export const QuestionCard = ({
  data,
}: DataMessagePartProps<QuestionPresentation>) => {
  const { answer, disabled } = useContext(QuestionContext);
  const arrival = useBlockArrival();
  const titleId = useId();
  const [picked, setPicked] = useState<string[]>([]);
  // Only a pick made here draws its check; history shows still marks.
  const [pickedHere, setPickedHere] = useState(false);
  const title = useRef<HTMLHeadingElement>(null);
  const pick = (text: string, selected: string[]) => {
    setPickedHere(true);
    answer(data.callId, text, selected);
    // The picked option leaves with the controls; keep focus on its Question.
    title.current?.focus();
  };
  const open = data.state === "open";
  const { question } = data;
  const toggle = (id: string) =>
    setPicked((current) =>
      current.includes(id)
        ? current.filter((value) => value !== id)
        : [...current, id]
    );
  if (data.state === "answered" || data.state === "passed") {
    return <DecidedQuestion data={data} />;
  }
  return (
    <Card
      asChild
      className={cn(artifactFrame, arrival?.className)}
      data-reduced-motion={arrival?.["data-reduced-motion"]}
    >
      <section
        aria-labelledby={titleId}
        data-slot="question-card"
        data-state={data.state}
      >
        <div className="grid grid-cols-[36px_minmax(0,1fr)] items-center gap-x-3">
          <span className={artifactIcon}>
            <MessageCircleQuestionMarkIcon
              className="size-5"
              aria-hidden="true"
            />
          </span>
          <div>
            <h3
              ref={title}
              id={titleId}
              tabIndex={-1}
              className={artifactTitle}
            >
              {question.question}
            </h3>
            <p className={artifactSummary}>
              {question.multiple ? "Choose any that apply" : "Choose one"}
            </p>
          </div>
        </div>
        {open ? (
          <OpenOptions
            data={data}
            labelledBy={titleId}
            picked={picked}
            onToggle={toggle}
            onPick={pick}
          />
        ) : (
          <DecidedOptions data={data} confirm={pickedHere} />
        )}
        <div
          className={cn(
            "mt-3 flex items-center justify-between gap-3",
            question.multiple ? "min-h-11" : "min-h-6"
          )}
        >
          <p
            className="text-label text-muted-foreground flex items-center gap-2"
            aria-live="polite"
          >
            {data.state === "sending" && (
              <CircleDashedIcon
                aria-hidden="true"
                className="animate-turn size-4 shrink-0"
              />
            )}
            {statusText(data, picked.length)}
          </p>
          {open && question.multiple && (
            <Button
              size="touch"
              disabled={disabled || !picked.length}
              onClick={() => pick(answerText(question, picked), picked)}
            >
              Send
            </Button>
          )}
        </div>
      </section>
    </Card>
  );
};
