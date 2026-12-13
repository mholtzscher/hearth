import {
  AlertDialog,
  AlertDialogBackdrop,
  AlertDialogClose as DecisionDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogTitle,
} from "@ui-sdk/react/alert-dialog";
import type { ReactNode } from "react";

import { centeredDialog, dialogBackdrop } from "./dialog";

const DecisionDialogDescription = ({ children }: { children: ReactNode }) => (
  <AlertDialogDescription className="text-muted-foreground mt-[14px] mb-5">
    {children}
  </AlertDialogDescription>
);

const DecisionDialog = ({
  title,
  onClose,
  pending = false,
  children,
}: {
  title: string;
  onClose: () => void;
  pending?: boolean;
  children: ReactNode;
}) => (
  <AlertDialog
    open
    dismissible={!pending}
    onOpenChange={(open, details) => {
      if (pending) {
        details.cancel();
      } else if (!open) {
        onClose();
      }
    }}
  >
    <AlertDialogBackdrop className={dialogBackdrop} />
    <AlertDialogContent className={centeredDialog}>
      <AlertDialogTitle className="text-title">{title}</AlertDialogTitle>
      {children}
    </AlertDialogContent>
  </AlertDialog>
);

export { DecisionDialog, DecisionDialogCancel, DecisionDialogDescription };
