import {
  Dialog as SdkDialog,
  DialogBackdrop,
  DialogClose,
  DialogContent as SdkDialogContent,
  DialogDescription as SdkDialogDescription,
  DialogTitle as SdkDialogTitle,
  DialogTrigger,
} from "@ui-sdk/react/dialog";
import type { ComponentProps } from "react";

import { cn } from "../lib/utils.ts";

const dialogBackdrop = "bg-background/[.667] fixed inset-0 m-0 h-auto w-auto";
const dialogSurface =
  "bg-gray-2 text-label text-foreground rounded-card shadow-[0_18px_60px_#0008] outline-none";
const centeredDialog = cn(
  dialogSurface,
  "border-gray-4 short:max-h-[calc(100dvh-40px)] short:overflow-y-auto fixed inset-0 m-auto h-fit w-[min(460px,calc(100vw-40px))] border p-6"
);
const sheetDialog = cn(
  dialogSurface,
  "before:bg-gray-6 w-full overflow-y-auto overscroll-contain rounded-b-none px-[22px] pt-[22px] pb-[max(24px,env(safe-area-inset-bottom))] before:mx-auto before:mt-[-10px] before:mb-[18px] before:block before:h-1 before:w-8 before:rounded-xs"
);

const Dialog = ({
  children,
  modal = true,
  presentation = "dialog",
  ...props
}: ComponentProps<typeof SdkDialog> & {
  presentation?: "dialog" | "sheet";
}) => (
  <SdkDialog modal={modal} presentation={presentation} {...props}>
    {modal === true && (
      <DialogBackdrop
        className={cn(
          dialogBackdrop,
          presentation === "sheet" && "bg-background/60"
        )}
      />
    )}
    {children}
  </SdkDialog>
);

type DialogContentProps = ComponentProps<typeof SdkDialogContent>;

const DialogContent = ({ className, ...props }: DialogContentProps) => (
  <SdkDialogContent
    className={(state) =>
      cn(
        state.presentation === "sheet" ? sheetDialog : centeredDialog,
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  />
);

const DialogTitle = ({
  className,
  ...props
}: ComponentProps<typeof SdkDialogTitle>) => (
  <SdkDialogTitle
    className={(state) =>
      cn(
        "text-title",
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  />
);

const DialogDescription = ({
  className,
  ...props
}: ComponentProps<typeof SdkDialogDescription>) => (
  <SdkDialogDescription
    className={(state) =>
      cn(
        "text-muted-foreground mt-[14px] mb-5",
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  />
);

const DialogFooter = ({ className, ...props }: ComponentProps<"div">) => (
  <div
    data-slot="dialog-footer"
    className={cn("flex flex-wrap justify-end gap-2", className)}
    {...props}
  />
);

export {
  centeredDialog,
  Dialog,
  dialogBackdrop,
  DialogTrigger,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogFooter,
  DialogClose,
};
export type { DialogContentProps };
