/**
 * A control's word that flips, such as Expand and Collapse. The other word
 * holds the same cell unseen, so the control keeps its size when it flips.
 */
export const SwapWord = ({ word, other }: { word: string; other: string }) => (
  <span
    data-other={other}
    className="grid justify-items-center after:invisible after:col-start-1 after:row-start-1 after:content-[attr(data-other)]"
  >
    <span className="col-start-1 row-start-1">{word}</span>
  </span>
);
