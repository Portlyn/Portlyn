"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Form, PasswordField, TextField } from "@/components/ui/field";
import { CopyLine } from "@/components/ui/notice";
import type { Prompt } from "./ssh-session";
import styles from "./terminal.module.css";

export function TrustDialog({ name, fingerprint, onAnswer }: { name: string; fingerprint: string; onAnswer: (yes: boolean) => void }) {
  return (
    <Dialog
      open
      sticky
      onClose={() => onAnswer(false)}
      title={`Is this ${name}?`}
      footer={
        <>
          <Button onClick={() => onAnswer(false)}>Cancel</Button>
          <Button variant="primary" onClick={() => onAnswer(true)}>
            Trust and connect
          </Button>
        </>
      }
    >
      <div className={styles.compare}>
        <p>Compare the fingerprint with the one on the machine.</p>
        <CopyLine value={fingerprint} label="Copy fingerprint" />
      </div>
    </Dialog>
  );
}

const FORM = "terminal-prompt";

export function PromptDialog({ prompt, onAnswer, onCancel }: { prompt: Prompt; onAnswer: (answers: string[]) => void; onCancel: () => void }) {
  const [answers, setAnswers] = useState(() => prompt.questions.map(() => ""));
  return (
    <Dialog
      open
      sticky
      onClose={onCancel}
      title="Sign in"
      footer={
        <>
          <Button onClick={onCancel}>Cancel</Button>
          <Button variant="primary" type="submit" form={FORM}>
            Continue
          </Button>
        </>
      }
    >
      <Form id={FORM} onSubmit={() => onAnswer(answers)}>
        {prompt.text ? <p>{prompt.text}</p> : null}
        {prompt.questions.map((question, index) => {
          const Input = question.echo ? TextField : PasswordField;
          return (
            <Input
              key={index}
              label={question.text}
              value={answers[index]}
              onChange={(value) => setAnswers(answers.map((old, at) => (at === index ? value : old)))}
              autoFocus={index === 0}
              autoComplete="off"
            />
          );
        })}
      </Form>
    </Dialog>
  );
}
