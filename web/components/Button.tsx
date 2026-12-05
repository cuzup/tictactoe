import type { ButtonHTMLAttributes } from "react";

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: "primary" | "secondary";
}

/**
 * Button is the app's standard button: blue "primary" for the main action,
 * outlined "secondary" for the rest.
 *
 * Example: <Button onClick={playAgain}>Play again</Button>
 */
export default function Button({ variant = "primary", className = "", ...props }: ButtonProps) {
  const look =
    variant === "primary"
      ? "bg-sky-600 text-white hover:bg-sky-700"
      : "border border-zinc-300 hover:bg-zinc-100 dark:border-zinc-700 dark:hover:bg-zinc-800";
  return (
    <button
      type="button"
      className={`rounded-lg px-4 py-2 font-semibold disabled:opacity-50 ${look} ${className}`}
      {...props}
    />
  );
}
