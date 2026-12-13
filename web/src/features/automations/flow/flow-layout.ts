import type { FlowBlock, FlowModel, FlowNodeData } from "./flow-model";

export interface Size {
  width: number;
  height: number;
}

/** Vertical room between nodes in a line: enough for a `+` on the connector. */
const lineGap = 44;
/** Room above and below a fork's sides: a side label and a `+`. */
const forkGap = 64;
/** Leave three lines below the connector bend for a Choose condition. */
const choiceGap = 144;
const choiceWidth = 240;
/** Horizontal room between a fork's sides. */
const sideGap = 32;
const asideGap = 48;

/** First-pass sizes before the browser has measured a node. */
const estimate = (data: FlowNodeData): Size => {
  switch (data.kind) {
    case "join": {
      return { width: 10, height: 10 };
    }
    case "noop": {
      return { width: 180, height: 52 };
    }
    case "stop":
    case "end": {
      return { width: 140, height: 34 };
    }
    case "start": {
      return { width: 280, height: data.trigger ? 78 : 56 };
    }
    default: {
      return { width: 280, height: 66 };
    }
  }
};

/**
 * Place a series-parallel plan top to bottom: each fork centres its sides
 * under the check in definition order, so Yes is always left of No and a
 * Choose's choices read left to right. Measured sizes replace estimates once
 * React Flow reports them.
 */
export const layoutFlow = (
  model: FlowModel,
  measured: ReadonlyMap<string, Size>
) => {
  const data = new Map(model.nodes.map((node) => [node.id, node.data]));
  const size = (id: string): Size => {
    const known = measured.get(id);
    const node = data.get(id);
    return known ?? (node ? estimate(node) : { width: 0, height: 0 });
  };
  type Row = Extract<FlowBlock, { type: "fork" | "fan-in" }>;
  const row = (block: Row, sizes: Size[]) => {
    const check = block.type === "fork" ? data.get(block.check) : undefined;
    const choose = check?.kind === "check" && check.step.kind === "choose";
    const widths = sizes.map((side) =>
      choose ? Math.max(choiceWidth, side.width) : side.width
    );
    const gap = choose ? choiceGap : forkGap;
    return {
      offset: block.type === "fork" ? size(block.check).height + gap : 0,
      widths,
      width:
        widths.reduce((sum, width) => sum + width, 0) +
        sideGap * Math.max(0, widths.length - 1),
      height: Math.max(1, ...sizes.map((side) => side.height)),
    };
  };
  const extents = new Map<FlowBlock, Size>();
  const measure = (block: FlowBlock): Size => {
    let result: Size;
    switch (block.type) {
      case "node": {
        result = size(block.id);
        break;
      }
      case "sequence": {
        const items = block.items.map(measure);
        result = {
          width: Math.max(0, ...items.map((item) => item.width)),
          height:
            items.reduce((total, item) => total + item.height, 0) +
            lineGap * Math.max(0, items.length - 1),
        };
        break;
      }
      case "fan-in":
      case "fork": {
        const sides = row(block, block.sides.map(measure));
        const checkWidth = block.type === "fork" ? size(block.check).width : 0;
        result = {
          width: Math.max(checkWidth, sides.width),
          height:
            sides.offset + sides.height + forkGap + size(block.join).height,
        };
        break;
      }
      case "aside": {
        const node = size(block.node);
        const aside = size(block.aside);
        result = {
          width: node.width + 2 * (asideGap + aside.width),
          height: Math.max(node.height, aside.height),
        };
        break;
      }
      default: {
        result = { width: 0, height: 0 };
      }
    }
    extents.set(block, result);
    return result;
  };

  const positions = new Map<string, { x: number; y: number }>();
  const put = (id: string, centerX: number, top: number) => {
    positions.set(id, { x: centerX - size(id).width / 2, y: top });
  };
  const place = (block: FlowBlock, centerX: number, top: number) => {
    switch (block.type) {
      case "node": {
        put(block.id, centerX, top);
        return;
      }
      case "sequence": {
        let y = top;
        for (const item of block.items) {
          place(item, centerX, y);
          y += (extents.get(item)?.height ?? 0) + lineGap;
        }
        return;
      }
      case "fan-in":
      case "fork": {
        if (block.type === "fork") {
          put(block.check, centerX, top);
        }
        const sides = row(
          block,
          block.sides.map((side) => extents.get(side) as Size)
        );
        let left = centerX - sides.width / 2;
        const sidesTop = top + sides.offset;
        for (const [index, side] of block.sides.entries()) {
          place(side, left + sides.widths[index] / 2, sidesTop);
          left += sides.widths[index] + sideGap;
        }
        put(block.join, centerX, sidesTop + sides.height + forkGap);
        return;
      }
      case "aside": {
        const node = size(block.node);
        const aside = size(block.aside);
        put(block.node, centerX, top);
        put(
          block.aside,
          centerX + node.width / 2 + asideGap + aside.width / 2,
          top + (node.height - aside.height) / 2
        );
        break;
      }
      default:
    }
  };

  measure(model.root);
  place(model.root, 0, 0);
  return positions;
};
