"use client";

import { type FormEvent, useState } from "react";

/** Longest name the server keeps; longer names would be cut there anyway. */
export const MAX_NAME = 32;

interface NameFormProps {
  initialName: string;
  onSubmit(name: string): void;
}

/**
 * NameForm is the start screen: pick a name, press Play.
 *
 * Example: <NameForm initialName="ann" onSubmit={connect} />
 */
export default function NameForm({ initialName, onSubmit }: NameFormProps) {
  const [name, setName] = useState(initialName);
  const trimmed = name.trim();

  /**
   * submit stops the browser's normal form post and hands the name on.
   *
   * Example: pressing Enter in the box with "ann" → onSubmit("ann")
   */
  function submit(e: FormEvent) {
    e.preventDefault();
    if (trimmed) onSubmit(trimmed);
  }

  return (
    <form onSubmit={submit} className="flex w-full max-w-xs flex-col gap-3">
      <label htmlFor="name" className="text-sm font-medium text-zinc-600 dark:text-zinc-400">
        Your name
      </label>
      <input
        id="name"
        autoFocus
        autoComplete="nickname"
        maxLength={MAX_NAME}
        value={name}
        onChange={(e) => setName(e.target.value)}
        placeholder="e.g. Ann"
        className="rounded-lg border border-zinc-300 bg-white px-3 py-2 text-lg outline-none focus:border-sky-500 focus:ring-2 focus:ring-sky-500/30 dark:border-zinc-700 dark:bg-zinc-900"
      />
      <button
        type="submit"
        disabled={!trimmed}
        className="rounded-lg bg-sky-600 px-4 py-2 text-lg font-semibold text-white hover:bg-sky-700 disabled:opacity-50"
      >
        Play
      </button>
    </form>
  );
}
