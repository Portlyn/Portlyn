"use client";

import RFB from "@novnc/novnc";
import { useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { LoadingPage } from "@/components/ui/empty";
import { Form, PasswordField, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { toast } from "@/components/ui/toast";
import { useT } from "@/lib/language";
import { endReason, openSocket, type TerminalInfo } from "./connection";
import { ConnectFrame, EndNotice, SessionFrame, useLeaveWarning } from "./frame";
import { KeyBar } from "./key-bar";
import { type KeyName, keysymOf, typedBetween } from "./keys";
import { TrustDialog } from "./questions";
import styles from "./terminal.module.css";

/** The type definitions do not know this method yet. */
type Client = RFB & { approveServer: () => void };

type Phase = "connecting" | "login" | "open" | "ended";

async function fingerprintOf(key: Uint8Array<ArrayBuffer>) {
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", key));
  return Array.from(digest, (byte) => byte.toString(16).padStart(2, "0")).join(":");
}

function LoginForm({ fields, onSubmit }: { fields: string[]; onSubmit: (values: { username: string; password: string }) => void }) {
  const t = useT();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const named = fields.includes("username");
  return (
    <Form onSubmit={() => onSubmit({ username, password })}>
      {named ? (
        <TextField label={t("terminal.userName")} value={username} onChange={setUsername} autoComplete="username" autoCapitalize="none" spellCheck={false} autoFocus />
      ) : null}
      <PasswordField label={t("signIn.password")} value={password} onChange={setPassword} autoComplete="current-password" autoFocus={!named} />
      <Button variant="primary" type="submit" wide>
        {t("connection.connect")}
      </Button>
    </Form>
  );
}

export default function VncView({ info }: { info: TerminalInfo }) {
  const t = useT();
  const [attempt, setAttempt] = useState(0);
  const [phase, setPhase] = useState<Phase>("connecting");
  const [reason, setReason] = useState("");
  const [refused, setRefused] = useState(false);
  const [fields, setFields] = useState<string[]>([]);
  const [fingerprint, setFingerprint] = useState("");
  const [ctrl, setCtrl] = useState(false);
  const [remoteText, setRemoteText] = useState("");
  const box = useRef<HTMLDivElement>(null);
  const typing = useRef<HTMLTextAreaElement>(null);
  const client = useRef<Client | null>(null);
  const leaving = useRef(false);
  useLeaveWarning(phase === "open");

  useEffect(() => {
    if (!box.current) return;
    let gone = false;
    leaving.current = false;
    const socket = openSocket();
    const rfb = new RFB(box.current, socket) as Client;
    rfb.scaleViewport = true;
    rfb.background = "#18181b";
    client.current = rfb;
    socket.addEventListener("close", (event) => {
      if (gone) return;
      const known = leaving.current ? Promise.resolve("closed") : endReason(event);
      void known.then((why) => {
        if (gone) return;
        client.current = null;
        setFingerprint("");
        setReason(why);
        setPhase("ended");
      });
    });
    rfb.addEventListener("connect", () => setPhase("open"));
    rfb.addEventListener("credentialsrequired", ({ detail }) => {
      setFields(detail.types);
      setPhase("login");
    });
    rfb.addEventListener("securityfailure", () => setRefused(true));
    rfb.addEventListener("clipboard", ({ detail }) => setRemoteText(detail.text));
    rfb.addEventListener("serververification", ({ detail }) => {
      void fingerprintOf(new Uint8Array(detail.publickey)).then(setFingerprint);
    });
    return () => {
      gone = true;
      client.current = null;
      rfb.disconnect();
    };
  }, [attempt]);

  // Hidden elements cannot take the focus, so this waits for the picture to show.
  useEffect(() => {
    if (phase === "open") client.current?.focus();
  }, [phase]);

  const again = () => {
    setRefused(false);
    setReason("");
    setRemoteText("");
    setPhase("connecting");
    setAttempt(attempt + 1);
  };

  const leave = () => {
    leaving.current = true;
    client.current?.disconnect();
  };

  const send = (key: string) => {
    const rfb = client.current;
    if (!rfb) return;
    if (ctrl) rfb.sendKey(keysymOf("Control"), "ControlLeft", true);
    rfb.sendKey(keysymOf(key), key);
    if (ctrl) rfb.sendKey(keysymOf("Control"), "ControlLeft", false);
    setCtrl(false);
  };

  const paste = () => {
    void navigator.clipboard.readText().then(
      (text) => {
        client.current?.clipboardPasteFrom(text);
        client.current?.focus();
        toast.success(t("terminal.clipboardSent"));
      },
      () => toast.error(null, t("terminal.clipboardDenied"))
    );
  };

  const clipboard = typeof navigator.clipboard?.readText === "function";
  const connected = phase === "open";
  const ending = refused ? (
    <Notice action={<Button onClick={again}>{t("action.retry")}</Button>}>{t("terminal.vncRefused")}</Notice>
  ) : (
    <EndNotice reason={reason} name={info.name} onAgain={again} />
  );
  return (
    <>
      <div hidden={!connected}>
        <SessionFrame
          info={info}
          buttons={
            <>
              {clipboard && remoteText ? (
                <Button onClick={() => void navigator.clipboard.writeText(remoteText).then(() => toast.success(t("action.copied")))}>{t("action.copy")}</Button>
              ) : null}
              {clipboard ? <Button onClick={paste}>{t("terminal.paste")}</Button> : null}
              <Button className={styles.wideOnly} onClick={() => client.current?.sendCtrlAltDel()}>
                Ctrl Alt Del
              </Button>
              <Button onClick={leave}>{t("connection.disconnect")}</Button>
            </>
          }
          keys={
            <KeyBar
              ctrl={ctrl}
              onCtrl={() => setCtrl(!ctrl)}
              onKey={(key: KeyName) => send(key)}
              onText={send}
              onKeyboard={() => typing.current?.focus()}
            />
          }
        >
          <div ref={box} className={styles.picture} />
          <textarea
            ref={typing}
            className={styles.typing}
            aria-label={t("terminal.keyboard")}
            tabIndex={-1}
            defaultValue=" "
            autoCapitalize="none"
            autoComplete="off"
            autoCorrect="off"
            spellCheck={false}
            data-before=" "
            onInput={(event) => {
              const field = event.currentTarget;
              for (const key of typedBetween(field.dataset.before ?? "", field.value)) send(key);
              if (field.value.length === 0 || field.value.length > 200) field.value = " ";
              field.dataset.before = field.value;
            }}
          />
        </SessionFrame>
      </div>
      {connected ? null : phase === "connecting" ? (
        <LoadingPage />
      ) : (
        <ConnectFrame info={info}>
          {phase === "ended" ? ending : <LoginForm fields={fields} onSubmit={(values) => client.current?.sendCredentials(values)} />}
        </ConnectFrame>
      )}
      {fingerprint ? (
        <TrustDialog
          name={info.name}
          fingerprint={fingerprint}
          onAnswer={(yes) => {
            setFingerprint("");
            if (yes) client.current?.approveServer();
            else leave();
          }}
        />
      ) : null}
    </>
  );
}
