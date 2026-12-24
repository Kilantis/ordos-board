import { Button } from "@kilantis/sienna/components/Button";
import { useQuery } from "@tanstack/react-query";
import { read } from "../api/http";
import { Note } from "../parts/note";
import { ThemeSwitch } from "../shell/theme";
import "./sign-in.css";

export const signInPath = "/sign-in";

export function SignIn() {
  const failed = new URLSearchParams(window.location.search).get("oidc") === "failed";
  const { data, isError } = useQuery({
    queryKey: ["oidc"],
    queryFn: () => read<{ enabled: boolean }>("/auth/oidc"),
    retry: false,
  });
  const unavailable = isError || data?.enabled === false;

  return (
    <main data-page="sign-in">
      <header className="sign-in-toolbar">
        <ThemeSwitch />
      </header>
      <form action="/api/v1/auth/oidc/start" method="get">
        <h1>ordos-board</h1>
        {failed && <input type="hidden" name="prompt" value="login" />}
        {(unavailable || failed) && (
          <Note error>
            {unavailable
              ? "Login is unavailable. Contact your administrator."
              : "Login failed. Try another account or contact your administrator."}
          </Note>
        )}
        <Button variant="primary" type="submit" disabled={!data?.enabled}>Login</Button>
      </form>
    </main>
  );
}
