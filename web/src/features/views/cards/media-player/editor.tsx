import { Select } from "../../../../components/select";
import { EditorField } from "../../editor/editor-label";
import { sourceOptions } from "../../editor/field-select";
import { TextField } from "../../editor/text-field";
import type { SensorChoice } from "../time-series/editor";
import { mediaPlayerLayouts, mediaPlayerSchema } from "./schema";
import type { MediaPlayerProps } from "./schema";

const layoutWords: Record<(typeof mediaPlayerLayouts)[number], string> = {
  card: "Card",
  tile: "Tile",
};

/** The MediaPlayer card's label, layout, and one hearth.mediaplayer/v1 source. */
export const MediaPlayerEditor = ({
  value,
  choices,
  onChange,
}: {
  value: MediaPlayerProps;
  choices: SensorChoice[];
  onChange: (value: MediaPlayerProps) => void;
}) => {
  const speakers = choices.filter(
    (choice) => choice.type === "hearth.mediaplayer/v1"
  );
  return (
    <>
      <TextField
        label="Card label"
        value={value.label ?? ""}
        optional
        schema={mediaPlayerSchema.shape.label}
        errorMessage="Use at most 120 characters for the card label."
        onChange={(label) => onChange({ ...value, label: label || undefined })}
      />
      <EditorField label="Layout">
        <Select
          size="auto"
          value={value.layout ?? "card"}
          options={mediaPlayerLayouts.map((layout) => ({
            value: layout,
            label: layoutWords[layout],
          }))}
          onValueChange={(next) =>
            onChange({
              ...value,
              layout: mediaPlayerLayouts.find((layout) => layout === next),
            })
          }
        />
      </EditorField>
      <EditorField label="Speaker">
        <Select
          size="auto"
          value={value.source.entity_id}
          options={sourceOptions(speakers, value.source.entity_id)}
          onValueChange={(id) => {
            const selected = speakers.find((choice) => choice.id === id);
            if (selected) {
              onChange({
                ...value,
                source: {
                  kind: "entity-state",
                  entity_id: selected.id,
                  entity_type: "hearth.mediaplayer/v1",
                },
              });
            }
          }}
        />
      </EditorField>
    </>
  );
};
