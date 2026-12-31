"use client";

import "@xterm/xterm/css/xterm.css";

import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import { useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";
import { useT } from "@/lib/language";
import { type TerminalInfo, endingOf } from "./connection";
import { ConnectFrame, EndNotice, SessionFrame, useLeaveWarning } from "./frame";
import { KeyBar } from "./key-bar";
import { type KeyName, sequenceOf, withCtrl } from "./keys";
import { PromptDialog, TrustDialog } from "./questions";
import { SshForm } from "./ssh-form";
import { type Credentials, type HostKey, openSsh, type Prompt, type SshSession } from "./ssh-session";
import styles from "./terminal.module.css";

type Phase = "idle" | "connecting" | "open" | "ended";

function visibleText(term: Terminal) {
  const buffer = term.buffer.active;
  const lines = Array.from({ length: term.rows }, (_, row) => buffer.getLine(buffer.viewportY + row)?.translateToString(true) ?? "");
  return lines.join("\n").trimEnd();
}

export default function SshView({ info }: { info: TerminalInfo }) {
  const t = useT();
  const [phase, setPhase] = useState<Phase>("idle");
  const [reason, setReason] = useState("");
  const [hostKey, setHostKey] = useState<HostKey | null>(null);
  const [prompt, setPrompt] = useState<Prompt | null>(null);
  const [ctrl, setCtrl] = useState(false);
  const [shellSeen, setShellSeen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const terminal = useRef<Terminal | null>(null);
  const session = useRef<SshSession | null>(null);
  const credentials = useRef<Credentials | null>(null);
  const username = useRef("");
  const ctrlHeld = useRef(false);
  ctrlHeld.current = ctrl;
  useLeaveWarning(phase === "open");

  useEffect(() => {
    if (!box.current) return;
    const term = new Terminal({
      cursorBlink: true,
      fontFamily: getComputedStyle(document.body).getPropertyValue("--font-mono") || "monospace",
      fontSize: 14,
      scrollback: 10_000,
      theme: { background: "#18181b", foreground: "#f4f4f5", cursor: "#f4f4f5", selectionBackground: "#7a55b380" }
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(box.current);
    term.attachCustomKeyEventHandler((event) => {
      if (event.type !== "keydown" || !event.ctrlKey || !event.shiftKey || event.code !== "KeyC") return true;
      event.preventDefault();
      if (term.hasSelection()) void navigator.clipboard?.writeText(term.getSelection());
      return false;
    });
    term.onData((text) => {
      session.current?.type(ctrlHeld.current ? withCtrl(text) : text);
      if (ctrlHeld.current) setCtrl(false);
    });
    term.onBinary((text) => session.current?.typeBinary(text));
    term.onResize(({ cols, rows }) => session.current?.resize(cols, rows));
    const observer = new ResizeObserver(() => {
      if (box.current?.clientWidth) fit.fit();
    });
    observer.observe(box.current);
    terminal.current = term;
    return () => {
      observer.disconnect();
      session.current?.close();
      term.dispose();
    };
  }, []);

  // Hidden elements cannot take the focus, so this waits for the terminal to show.
  useEffect(() => {
    if (phase === "open") terminal.current?.focus();
  }, [phase]);

  const connect = (login: Credentials) => {
    const term = terminal.current;
    if (!term) return;
    credentials.current = login;
    username.current = login.username;
    setReason("");
    setPhase("connecting");
    session.current = openSsh(
      login,
      { cols: term.cols, rows: term.rows },
      {
        onConnected: () => {
          term.reset();
          setPrompt(null);
          setShellSeen(true);
          setPhase("open");
        },
        onOutput: (data, done) => term.write(data, done),
        onHostKey: setHostKey,
        onPrompt: setPrompt,
        onEnd: (why) => {
          if (!endingOf(why, info.name).resume) credentials.current = null;
          session.current = null;
          setHostKey(null);
          setPrompt(null);
          setCtrl(false);
          setReason(why);
          setPhase("ended");
        }
      }
    );
  };

  const again = () => {
    if (credentials.current) {
      connect(credentials.current);
      return;
    }
    setShellSeen(false);
    setReason("");
    setPhase("idle");
  };

  const press = (key: KeyName) => {
    session.current?.type(sequenceOf(key, Boolean(terminal.current?.modes.applicationCursorKeysMode), ctrl));
    setCtrl(false);
  };

  const copy = () => {
    const term = terminal.current;
    if (!term) return;
    void navigator.clipboard.writeText(term.hasSelection() ? term.getSelection() : visibleText(term)).then(() => toast.success(t("action.copied")));
    term.focus();
  };

  const paste = () => {
    void navigator.clipboard.readText().then(
      (text) => {
        terminal.current?.paste(text);
        terminal.current?.focus();
      },
      () => toast.error(null, t("terminal.clipboardDenied"))
    );
  };

  const clipboard = typeof navigator.clipboard?.readText === "function";
  const connected = phase === "open";
  return (
    <>
      <div hidden={!shellSeen}>
        <SessionFrame
          info={info}
          notice={shellSeen && phase === "ended" ? <EndNotice reason={reason} name={info.name} onAgain={again} /> : null}
          buttons={
            <>
              {clipboard ? <Button onClick={copy}>{t("action.copy")}</Button> : null}
              {clipboard && connected ? <Button onClick={paste}>{t("terminal.paste")}</Button> : null}
              {connected ? <Button onClick={() => session.current?.close()}>{t("connection.disconnect")}</Button> : null}
            </>
          }
          keys={
            connected ? (
              <KeyBar ctrl={ctrl} onCtrl={() => setCtrl(!ctrl)} onKey={press} onText={(text) => session.current?.type(text)} />
            ) : null
          }
        >
          <div ref={box} className={styles.terminal} />
        </SessionFrame>
      </div>
      {shellSeen ? null : (
        <ConnectFrame info={info}>
          {phase === "ended" ? <EndNotice reason={reason} name={info.name} /> : null}
          <SshForm username={username.current} busy={phase === "connecting"} onSubmit={connect} />
        </ConnectFrame>
      )}
      {hostKey ? (
        <TrustDialog
          name={info.name}
          fingerprint={hostKey.fingerprint}
          onAnswer={(yes) => {
            setHostKey(null);
            session.current?.trust(yes);
          }}
        />
      ) : null}
      {prompt ? (
        <PromptDialog
          prompt={prompt}
          onCancel={() => session.current?.close()}
          onAnswer={(answers) => {
            setPrompt(null);
            session.current?.answer(answers);
          }}
        />
      ) : null}
    </>
  );
}
