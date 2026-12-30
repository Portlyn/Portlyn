import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";

/** Shown instead of the delete question while other entries still need this one. */
export function InUseDialog({
  open,
  onClose,
  name,
  usedBy
}: {
  open: boolean;
  onClose: () => void;
  name?: string;
  usedBy: string;
}) {
  return (
    <Dialog open={open} onClose={onClose} title={`${name} is in use`} footer={<Button onClick={onClose}>Close</Button>}>
      <p>Delete or change {usedBy} first.</p>
    </Dialog>
  );
}
