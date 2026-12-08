import { Button } from "@kilantis/sienna/components/Button";
import { Field } from "@kilantis/sienna/components/Field";
import { useState } from "react";
import type { FormEvent, ReactElement } from "react";
import { useNavigate } from "@tanstack/react-router";
import { signIn } from "../api/api";
import { errorMessage } from "../api/errors";
import { Note } from "../parts/note";
import { ThemeSwitch } from "../shell/theme";
import { useQueryClient } from "@tanstack/react-query";
import "./sign-in.css";

/** Sign-in is outside the application layout. */
export const signInPath = "/sign-in";

/** Open a browser session with the board. */
export function SignIn(): ReactElement {
  const go = useNavigate();
  const cache = useQueryClient();
  const [account, setAccount] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | undefined>(undefined);
  const [isSubmitting, setSubmitting] = useState(false);

  async function submit(sent: FormEvent): Promise<void> {
    sent.preventDefault();
    setSubmitting(true);
    setError(undefined);
    try {
      const answer = await signIn({ account, password });
      if (answer.ok) {
        cache.clear();
        cache.setQueryData(["session"], answer);
        void go({ to: "/" });
      } else setError(errorMessage(answer.error));
    } catch {
      setError("Could not sign in. Please try again.");
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className="way" data-page="sign-in">
      <header className="sign-in-toolbar">
        <ThemeSwitch />
      </header>
      <div className="box">
        <div className="box__b">
          <div className="box__m" aria-hidden="true">
            d
          </div>
          <div className="box__n">ordos-board</div>
        </div>

        <div className="card">
          <div className="card__h">
            <span className="card__k">Sign in</span>
          </div>
          <div className="card__b">
            <form className="f" onSubmit={(sent) => void submit(sent)}>
              <Field label="Login" id="sign-in-account">
                {(control) => (
                  <input
                    {...control}
                    type="text"
                    autoComplete="username"
                    value={account}
                    onChange={(typed) => setAccount(typed.target.value)}
                  />
                )}
              </Field>
              <Field label="Password" id="sign-in-password">
                {(control) => (
                  <input
                    {...control}
                    type="password"
                    autoComplete="current-password"
                    value={password}
                    onChange={(typed) => setPassword(typed.target.value)}
                  />
                )}
              </Field>
              <Button variant="primary" type="submit" disabled={isSubmitting}>
                {isSubmitting ? "Signing in" : "Sign in"}
              </Button>
            </form>
            {error !== undefined && <Note error>{error}</Note>}
          </div>
        </div>
      </div>
    </div>
  );
}
