import { Fragment } from "react";
import { Link } from "react-router-dom";

import { ExpressionCode } from "../automation-code";
import {
  ConditionText,
  EntityRef,
  readLinkClass,
  TriggerText,
} from "../automation-read";
import type { ReadReferences } from "../automation-read";
import type { Phrase, PlainPart } from "../plain-wording";

const capitalized = (text: string) =>
  text.length > 0 ? text[0].toUpperCase() + text.slice(1) : text;

const Part = ({
  ctx,
  part,
  first,
}: {
  ctx: ReadReferences;
  part: PlainPart;
  first: boolean;
}) => {
  if (typeof part === "string" || "keyword" in part) {
    const text = typeof part === "string" ? part : part.keyword;
    return first ? capitalized(text) : text;
  }
  if ("entity" in part) {
    return <EntityRef ctx={ctx} id={part.entity} />;
  }
  if ("automation" in part) {
    return (
      <Link
        className={readLinkClass}
        to={`/automations/${encodeURIComponent(part.automation)}`}
        title={part.automation}
      >
        {ctx.childName(part.automation) ?? part.automation}
      </Link>
    );
  }
  if ("history" in part) {
    return (
      <Link
        className={readLinkClass}
        to={`/automations/${encodeURIComponent(part.history.automation)}?history_id=${encodeURIComponent(part.history.entry)}`}
      >
        {part.history.text}
      </Link>
    );
  }
  if ("quote" in part) {
    return `“${part.quote}”`;
  }
  if ("expression" in part) {
    return <ExpressionCode source={part.expression} />;
  }
  if ("exactCondition" in part) {
    return (
      <ConditionText
        ctx={ctx}
        condition={part.exactCondition}
        path={part.path}
      />
    );
  }
  return <TriggerText ctx={ctx} trigger={part.exactTrigger} path={part.path} />;
};

/** A household phrase: Entities as the read view's links, exact parts in its wording. */
export const PlainPhrase = ({
  ctx,
  phrase,
  capitalize = true,
}: {
  ctx: ReadReferences;
  phrase: Phrase;
  /** Whether the phrase starts a sentence; false inside one, as after "If". */
  capitalize?: boolean;
}) =>
  // Phrases are rebuilt from the definition on each render; position is their identity.
  phrase.map((part, index) => (
    <Fragment key={index}>
      <Part ctx={ctx} part={part} first={capitalize && index === 0} />
    </Fragment>
  ));
