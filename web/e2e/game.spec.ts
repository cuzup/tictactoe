import { spawn } from "node:child_process";
import path from "node:path";
import { type Browser, type Page, expect, test } from "@playwright/test";
import { E2E } from "../playwright.config";

/** The Go bot client built by `make build` (the config's first webServer does that). */
const CLIENT_BIN = path.resolve(__dirname, "../../bin/client");

/**
 * joinGame opens the app in a fresh browser context (like a separate
 * person) and enters the queue under the given name.
 *
 * Example: const ann = await joinGame(browser, "ann") // ann is waiting or playing
 */
async function joinGame(browser: Browser, name: string): Promise<Page> {
  const ctx = await browser.newContext();
  const page = await ctx.newPage();
  await page.goto("/");
  await page.getByLabel("Your name").fill(name);
  await page.getByRole("button", { name: "Play" }).click();
  return page;
}

/**
 * isOver says whether a page shows the end-of-game buttons.
 *
 * Example: await isOver(page) → true after game_over
 */
async function isOver(page: Page): Promise<boolean> {
  return page.getByRole("button", { name: "Play again" }).isVisible();
}

/**
 * playOut makes the pages take turns, each clicking its first free square
 * when its status says "Your turn", until every page shows the result.
 *
 * Example: await playOut([ann, bob]) // both now show "Play again"
 */
async function playOut(pages: Page[]): Promise<void> {
  await expect
    .poll(
      async () => {
        let done = 0;
        for (const page of pages) {
          if (await isOver(page)) {
            done++;
            continue;
          }
          if ((await page.getByRole("status").innerText()) === "Your turn") {
            await page.locator("[data-cell]:enabled").first().click();
          }
        }
        return done;
      },
      { timeout: 20_000, intervals: [100] },
    )
    .toBe(pages.length);
}

test("two people play a full game, then play again", async ({ browser }) => {
  const ann = await joinGame(browser, "ann");
  await expect(ann.getByRole("status")).toHaveText("Waiting for an opponent…");
  const bob = await joinGame(browser, "bob");

  // Each sees the other as the opponent.
  await expect(ann.getByLabel("Opponent: bob", { exact: false })).toBeVisible();
  await expect(bob.getByLabel("Opponent: ann", { exact: false })).toBeVisible();

  await playOut([ann, bob]);

  // Both boards are identical, and the results agree.
  const boards = await Promise.all(
    [ann, bob].map((p) => p.locator("[data-cell]").evaluateAll((cells) => cells.map((c) => c.textContent).join(""))),
  );
  expect(boards[0]).toBe(boards[1]);
  const results = await Promise.all([ann, bob].map((p) => p.getByRole("status").innerText()));
  const won = results.filter((r) => r.startsWith("You win")).length;
  const lost = results.filter((r) => r.startsWith("You lose")).length;
  const drew = results.filter((r) => r === "It's a draw.").length;
  expect([won, lost, drew]).toEqual(drew ? [0, 0, 2] : [1, 1, 0]);
  if (!drew) await expect(ann.locator('[aria-label$="winning line"]')).toHaveCount(3);

  // Play again puts both back into a new game.
  await ann.getByRole("button", { name: "Play again" }).click();
  await bob.getByRole("button", { name: "Play again" }).click();
  for (const page of [ann, bob]) {
    await expect(page.getByRole("button", { name: "Leave game" })).toBeVisible();
  }
});

test("a person plays the Go bot using the keyboard", async ({ browser }) => {
  const bot = spawn(CLIENT_BIN, ["-addr", E2E.tcpAddr, "-name", "robo", "-games", "1", "-delay", "100ms"]);
  try {
    const ann = await joinGame(browser, "ann");
    await expect(ann.getByLabel("Opponent: robo", { exact: false })).toBeVisible();

    await expect
      .poll(
        async () => {
          if (await isOver(ann)) return true;
          if ((await ann.getByRole("status").innerText()) === "Your turn") {
            await expect(ann.getByLabel(/seconds left/)).toBeVisible(); // the turn countdown
            const cell = Number(await ann.locator("[data-cell]:enabled").first().getAttribute("data-cell"));
            await ann.keyboard.press(String(cell + 1)); // keys 1–9
          }
          return false;
        },
        { timeout: 20_000, intervals: [100] },
      )
      .toBe(true);
    // The bot plays win/block/center, and we play the first free square: we can't win.
    await expect(ann.getByRole("status")).toHaveText(/^(You lose|It's a draw)/);
  } finally {
    bot.kill("SIGINT");
  }
});

test("leaving mid-game gives the opponent the win", async ({ browser }) => {
  const ann = await joinGame(browser, "ann");
  await expect(ann.getByRole("status")).toHaveText("Waiting for an opponent…");
  const bob = await joinGame(browser, "bob");
  await expect(bob.getByRole("button", { name: "Leave game" })).toBeVisible();

  await bob.getByRole("button", { name: "Leave game" }).click();
  await expect(bob.getByLabel("Your name")).toBeVisible(); // back at the start
  await expect(ann.getByRole("status")).toHaveText("You win: bob left the game.");
  await expect(ann.getByLabel("Score")).toHaveText("1 W · 0 L · 0 D");
});
