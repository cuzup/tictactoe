import { type Notice, noticeText } from "@/lib/game";

/**
 * NoticeToast shows a server error briefly at the top of the screen. It
 * needs no timer: it's re-created for every new notice (key = seq), and a
 * CSS animation fades it in, holds it, and fades it out.
 *
 * Example: <NoticeToast notice={{ code: "cell_taken", msg: "...", seq: 3 }} />
 */
export default function NoticeToast({ notice }: { notice: Notice | null }) {
  if (!notice) return null;
  return (
    <div
      key={notice.seq}
      role="alert"
      className="animate-notice pointer-events-none fixed top-4 left-1/2 -translate-x-1/2 rounded-lg bg-zinc-900 px-4 py-2 text-sm text-white shadow-lg dark:bg-zinc-100 dark:text-zinc-900"
    >
      {noticeText(notice)}
    </div>
  );
}
