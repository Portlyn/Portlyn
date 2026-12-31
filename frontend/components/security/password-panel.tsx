"use client";

import { useState } from "react";

import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Drawer, DrawerButtons } from "@/components/ui/dialog";
import { Form, PasswordField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { toast } from "@/components/ui/toast";
import { changeOwnPassword } from "@/lib/auth";

const FORM = "password-form";

export function PasswordPanel() {
  const [open, setOpen] = useState(false);
  const { busy, error, setError, run } = useSubmit();

  const show = () => {
    setError(null);
    setOpen(true);
  };
  const save = async (current: string, next: string) => {
    if (await run("save", () => changeOwnPassword(current, next), "The password could not be changed.")) {
      setOpen(false);
      toast.success("Password changed, your other sessions are signed out");
    }
  };

  return (
    <Panel>
      <PanelHead title="Password">
        <Button onClick={show}>Change password</Button>
      </PanelHead>
      <Drawer
        open={open}
        onClose={() => setOpen(false)}
        title="Change password"
        footer={<DrawerButtons form={FORM} busy={busy !== null} onCancel={() => setOpen(false)} />}
      >
        <PasswordForm error={error} onSubmit={(current, next) => void save(current, next)} />
      </Drawer>
    </Panel>
  );
}

function PasswordForm({ error, onSubmit }: { error: string | null; onSubmit: (current: string, next: string) => void }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [repeated, setRepeated] = useState("");
  const [checked, setChecked] = useState(false);
  const errors = {
    current: current ? null : "Enter your current password",
    next: next.length < 8 ? "At least 8 characters" : null,
    repeated: next === repeated ? null : "The passwords do not match"
  };

  return (
    <Form id={FORM} onSubmit={() => (Object.values(errors).some(Boolean) ? setChecked(true) : onSubmit(current, next))}>
      {error ? <Notice>{error}</Notice> : null}
      <PasswordField
        label="Current password"
        autoComplete="current-password"
        value={current}
        onChange={setCurrent}
        error={checked && errors.current}
      />
      <PasswordField
        label="New password"
        autoComplete="new-password"
        hint="At least 8 characters"
        value={next}
        onChange={setNext}
        error={checked && errors.next}
      />
      <PasswordField
        label="Repeat new password"
        autoComplete="new-password"
        value={repeated}
        onChange={setRepeated}
        error={checked && errors.repeated}
      />
    </Form>
  );
}
