import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
// Load shared styles before page-specific overrides.
import "../styles/ds.css";
import { router } from "./router";
import { queryClient } from "./shell/queries";
import { readTheme, applyTheme } from "./shell/theme";

// Apply the theme before rendering to avoid a flash of the wrong colors.
applyTheme(readTheme());

const root = document.getElementById("root");
if (root === null) {
  throw new Error("Missing #root element");
}
createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
);
