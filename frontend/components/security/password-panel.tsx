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
import { useT } from "@/lib/language";

const FORM = "password-form";

export function PasswordPanel() {
  const t = useT();
  const [open, setOpen] = useState(false);
  const { busy, error, setError, run } = useSubmit();

  const show = () => {
    setError(null);
    setOpen(true);
  };
  const save = async (current: string, next: string) => {
    if (await run("save", () => changeOwnPassword(current, next), t("password.changeFailed"))) {
      setOpen(false);
      toast.success(t("password.changed"));
    }
  };

  return (
    <Panel>
      <PanelHead title={t("password.title")}>
        <Button onClick={show}>{t("password.change")}</Button>
      </PanelHead>
      <Drawer
        open={open}
        onClose={() => setOpen(false)}
        title={t("password.change")}
        footer={<DrawerButtons form={FORM} busy={busy !== null} onCancel={() => setOpen(false)} />}
      >
        <PasswordForm error={error} onSubmit={(current, next) => void save(current, next)} />
      </Drawer>
    </Panel>
  );
}

function PasswordForm({ error, onSubmit }: { error: string | null; onSubmit: (current: string, next: string) => void }) {
  const t = useT();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [repeated, setRepeated] = useState("");
  const [checked, setChecked] = useState(false);
  const errors = {
    current: current ? null : t("password.enterCurrent"),
    next: next.length < 8 ? t("password.length") : null,
    repeated: next === repeated ? null : t("password.mismatch")
  };

  return (
    <Form id={FORM} onSubmit={() => (Object.values(errors).some(Boolean) ? setChecked(true) : onSubmit(current, next))}>
      {error ? <Notice>{error}</Notice> : null}
      <PasswordField
        label={t("password.current")}
        autoComplete="current-password"
        value={current}
        onChange={setCurrent}
        error={checked && errors.current}
      />
      <PasswordField
        label={t("password.new")}
        autoComplete="new-password"
        hint={t("password.length")}
        value={next}
        onChange={setNext}
        error={checked && errors.next}
      />
      <PasswordField
        label={t("password.repeat")}
        autoComplete="new-password"
        value={repeated}
        onChange={setRepeated}
        error={checked && errors.repeated}
      />
    </Form>
  );
}
