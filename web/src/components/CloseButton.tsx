import { CloseIcon } from "./Icons";
import { IconButton, type IconButtonProps } from "./ui/Button";

/**
 * The sizes of a close button (mockups E53, E55): in the head of a dialog, in the head of a
 * panel, in a row (a message, a list, the tabs of the panel below) and on a chip.
 */
const looks = { dialog: [30, 14], panel: [24, 14], row: [20, 12], chip: [16, 12] } as const;

/** A close or remove button: the symbol, a name for screen readers (label), hover with muted. */
export function CloseButton({ size, ...rest }: { size: keyof typeof looks } & Omit<IconButtonProps, "size" | "framed" | "pressed" | "children">) {
  const [box, icon] = looks[size];
  return (
    <IconButton size={box} {...rest}>
      <CloseIcon width={icon} height={icon} />
    </IconButton>
  );
}
