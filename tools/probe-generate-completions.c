/* Print what isocline's Tab does, so that the Go port can be checked
   against it. Tab runs edit_generate_completions: it asks the completer,
   and then does one of three things. With no completion it beeps. With one
   it applies it, and pushes the autotab event back when complete_autotab
   is on and the line changed. With more it puts in what every completion
   shares, unless the completer offered as many as it was allowed and so
   probably has more, sorts them and opens the menu.

   tools/probe-completion-menu.c records the menu on its own, with the
   completions already in place. This records the step before it: which
   branch runs, what the shared start puts in, and what the menu then
   draws. The menu reads its own keys in the C, so each case loads the
   keys that close it into the tty first, as that probe does.

   The terminal, the tty and the capture thread are those of
   tools/probe-completion-menu.c, for the reasons given there. The beep of
   the first branch goes to the standard error in the C and in the port, so
   neither records it.

   The output is a golden file. */
#define _XOPEN_SOURCE 700
#define _DEFAULT_SOURCE
#if defined(__APPLE__)
/* cfmakeraw is a BSD extension, and asking for _XOPEN_SOURCE hides it on
   macOS. This asks for it back. */
#define _DARWIN_C_SOURCE
#endif

#include "isocline.c"

#include <stdio.h>
#include <string.h>
#include <stdlib.h>
#include <fcntl.h>
#include <poll.h>
#include <pthread.h>
#include <errno.h>
#include <time.h>

static alloc_t probe_mem = { &malloc, &realloc, &free };
static int leader_fd = -1, follower_fd = -1, idle_fd = -1;

static int open_pty(int cols, int rows) {
  leader_fd = posix_openpt(O_RDWR | O_NOCTTY);
  if (leader_fd < 0) return -1;
  if (grantpt(leader_fd) < 0 || unlockpt(leader_fd) < 0) return -1;
  char* name = ptsname(leader_fd);
  if (name == NULL) return -1;
  follower_fd = open(name, O_RDWR | O_NOCTTY);
  if (follower_fd < 0) return -1;
  struct termios tio;
  if (tcgetattr(follower_fd, &tio) == 0) { cfmakeraw(&tio); tcsetattr(follower_fd, TCSANOW, &tio); }
  struct winsize ws;
  memset(&ws, 0, sizeof(ws));
  ws.ws_col = (unsigned short)cols; ws.ws_row = (unsigned short)rows;
  if (ioctl(follower_fd, TIOCSWINSZ, &ws) < 0) return -1;
  return 0;
}

static void print_esc(const char* s, ssize_t n) {
  if (n <= 0) { printf("-"); return; }
  for (ssize_t i = 0; i < n; i++) {
    unsigned char c = (unsigned char)s[i];
    if (c == 0x1b) printf("\\e");
    else if (c == '\\') printf("\\\\");
    else if (c == '\r') printf("\\r");
    else if (c == '\n') printf("\\n");
    else if (c == ' ') printf("\\s");
    else if (c < 0x20 || c >= 0x7f) printf("\\x%02x", c);
    else printf("%c", c);
  }
}

/* What has been drawn since the last emit.

   A thread does the reading rather than emit itself, because the menu draws
   without ever giving the probe a chance to read: it fills the pseudo
   terminal, the write inside term_flush blocks waiting for someone to take
   the bytes, and the probe stops for good. That is not hypothetical. An
   earlier version read only between cases and ran to the end for as long as
   the drawing had no color in it; defining the styles made every row longer
   and it hung part way through, at the widest set of completions. */
#define CAPMAX (1 << 20)
static char capbuf[CAPMAX];
static size_t caplen = 0;
static pthread_mutex_t caplock = PTHREAD_MUTEX_INITIALIZER;

static void* capture_thread(void* arg) {
  (void)arg;
  char buf[4096];
  for (;;) {
    ssize_t n = read(leader_fd, buf, sizeof(buf));
    if (n < 0) { if (errno == EINTR) continue; break; }
    if (n == 0) break;
    pthread_mutex_lock(&caplock);
    if (caplen + (size_t)n <= CAPMAX) { memcpy(capbuf + caplen, buf, (size_t)n); caplen += (size_t)n; }
    pthread_mutex_unlock(&caplock);
  }
  return NULL;
}

/* Print everything drawn since the last call, and forget it.

   The caller has already flushed, so the bytes are in the pseudo terminal
   and the thread will have them shortly. Wait until the count stops growing
   rather than for a fixed time, so a large case is not cut short. */
static void emit(void) {
  size_t seen = (size_t)-1;
  for (;;) {
    struct timespec ts = { 0, 10 * 1000 * 1000 };
    nanosleep(&ts, NULL);
    pthread_mutex_lock(&caplock);
    size_t now = caplen;
    pthread_mutex_unlock(&caplock);
    if (now == seen) break;
    seen = now;
  }
  pthread_mutex_lock(&caplock);
  print_esc(capbuf, (ssize_t)caplen);
  caplen = 0;
  pthread_mutex_unlock(&caplock);
}

static ic_env_t env;
static editor_t eb;
static tty_t probe_tty;

/* Load the bytes a case types. tty_cpop takes from the end, so they go in
   backwards and byte 0 comes out first. */
static void tty_reset(const char* keys, bool utf8) {
  ssize_t n = (ssize_t)strlen(keys);
  if (n > TTY_PUSH_MAX) { fprintf(stderr, "case too long\n"); exit(1); }
  memset(&probe_tty, 0, sizeof(probe_tty));
  probe_tty.mem = &probe_mem;
  probe_tty.fd_in = idle_fd;
  probe_tty.is_utf8 = utf8;
  probe_tty.esc_initial_timeout = 0;
  probe_tty.esc_timeout = 0;
  for (ssize_t i = 0; i < n; i++) {
    probe_tty.cpushbuf[i] = (uint8_t)keys[n - i - 1];
  }
  probe_tty.cpush_count = n;
}

/* What a completer offers. delete is how many bytes before the cursor a
   completion takes away. */
typedef struct { const char* rep; const char* disp; const char* help; int del; } gentry_t;

static const gentry_t set_one[] = { {"select", "", "", 2} };
/* The one completion is what the line already reads, so applying it
   changes nothing and no autotab event is pushed. */
static const gentry_t set_same[] = { {"se", "", "", 2} };
static const gentry_t set_onehelp[] = { {"select", "SELECT", "a statement", 2} };
/* They share "select", which goes in before the menu opens. */
static const gentry_t set_shared[] = {
  {"selective", "", "", 2}, {"select", "", "", 2}, {"selection", "", "", 2}
};
/* They share nothing, and the menu sorts them. */
static const gentry_t set_unshared[] = {
  {"zeta", "", "", 2}, {"alpha", "", "", 2}, {"mid", "", "", 2}
};
/* They take away different amounts, and both read "select" once applied. */
static const gentry_t set_mixed[] = {
  {"select", "", "", 2}, {"lection", "", "", 0}, {"elector", "", "", 1}
};
/* Outside ASCII. They share two whole characters. Two that share the first
   byte of a character as well, such as \xe6\x97\xa5\xe6\x9c\xac and
   \xe6\x97\xa5\xe6\x9b\x9c, are not here: the C puts that byte in, and the
   port departs from it there (TestTabEndsAtAWholeCharacter). */
static const gentry_t set_utf8[] = {
  {"\xe6\x97\xa5\xe6\x9c\xac\xe8\xaa\x9e", "", "", 2}, {"\xe6\x97\xa5\xe6\x9c\xac", "", "", 2}
};

/* A set that the completer makes by number: count completions, each the
   stem and three digits. */
typedef struct { const char* name; const gentry_t* items; int count; const char* stem; } gset_t;
static const gset_t sets[] = {
  {"none",     NULL,         0, NULL},
  {"one",      set_one,      1, NULL},
  {"same",     set_same,     1, NULL},
  {"onehelp",  set_onehelp,  1, NULL},
  {"shared",   set_shared,   3, NULL},
  {"unshared", set_unshared, 3, NULL},
  {"mixed",    set_mixed,    3, NULL},
  {"utf8",     set_utf8,     2, NULL},
  /* One fewer than IC_MAX_COMPLETIONS_TO_TRY, so every completion is known
     and the shared "select" goes in. */
  {"n249",     NULL,       249, "select"},
  /* Exactly IC_MAX_COMPLETIONS_TO_TRY, so the completer probably has more,
     and nothing goes in before the menu, which offers the rest. */
  {"n250",     NULL,       250, "select"},
  /* More than the completer is allowed to give on the first call. */
  {"n300",     NULL,       300, "select"}
};

static const gset_t* current = NULL;

static void probe_completer(ic_completion_env_t* cenv, const char* prefix) {
  (void)prefix;
  if (current->stem != NULL) {
    char buf[64];
    for (int i = 0; i < current->count; i++) {
      snprintf(buf, sizeof(buf), "%s%03d", current->stem, i);
      if (!ic_add_completion_prim(cenv, buf, NULL, NULL, 2, 0)) return;
    }
    return;
  }
  for (int i = 0; i < current->count; i++) {
    const gentry_t* it = &current->items[i];
    if (!ic_add_completion_prim(cenv, it->rep,
                                (it->disp[0] == 0 ? NULL : it->disp),
                                (it->help[0] == 0 ? NULL : it->help), it->del, 0)) return;
  }
}

/* The keys each case types once the menu is open, as the bytes a terminal
   sends. A case that opens no menu reads none of them. */
typedef struct { const char* name; const char* keys; } script_t;
static const script_t scripts[] = {
  {"esc",        "\x1b"},
  {"enter",      "\r"},
  {"down-enter", "\x1b[B\r"},
  {"tab-enter",  "\t\r"},
  {"pagedown",   "\x1b[6~"},
  {"letter",     "x"}
};

/* The lines Tab is pressed on: the cursor at the end, and before more text. */
static const char* lines[] = { "se", "se rest" };

int main(void) {
  int fds[2];
  if (pipe(fds) != 0) { fprintf(stderr, "no pipe\n"); return 1; }
  idle_fd = fds[0];
  /* tty_readc_noblock asks FIONREAD about file descriptor 0 rather than its
     own, so the same idle pipe goes there too. */
  if (dup2(idle_fd, 0) < 0) { fprintf(stderr, "no dup2\n"); return 1; }
  if (open_pty(41, 6) < 0) { fprintf(stderr, "no pty\n"); return 1; }
  pthread_t capturer;
  if (pthread_create(&capturer, NULL, &capture_thread, NULL) != 0) {
    fprintf(stderr, "no capture thread\n"); return 1;
  }
  pthread_detach(capturer);
  setenv("TERM", "xterm-256color", 1);
  unsetenv("COLORTERM"); unsetenv("NO_COLOR"); unsetenv("COLUMNS"); unsetenv("LINES");

  memset(&env, 0, sizeof(env));
  env.mem = &probe_mem;
  env.term = term_new(&probe_mem, NULL, false, true, follower_fd);
  env.tty = &probe_tty;
  env.bbcode = bbcode_new(&probe_mem, env.term);
  /* The styles ic_env_new defines, as tools/probe-completion-menu.c
     defines them. */
  bbcode_style_def(env.bbcode, "ic-prompt",    "ansi-green");
  bbcode_style_def(env.bbcode, "ic-info",      "ansi-darkgray");
  bbcode_style_def(env.bbcode, "ic-diminish",  "ansi-lightgray");
  bbcode_style_def(env.bbcode, "ic-emphasis",  "#ffffd7");
  bbcode_style_def(env.bbcode, "ic-hint",      "ansi-darkgray");
  bbcode_style_def(env.bbcode, "ic-error",     "#d70000");
  bbcode_style_def(env.bbcode, "ic-bracematch","ansi-white");
  bbcode_style_def(env.bbcode, "keyword",  "#569cd6");
  bbcode_style_def(env.bbcode, "control",  "#c586c0");
  bbcode_style_def(env.bbcode, "number",   "#b5cea8");
  bbcode_style_def(env.bbcode, "string",   "#ce9178");
  bbcode_style_def(env.bbcode, "comment",  "#6A9955");
  bbcode_style_def(env.bbcode, "type",     "darkcyan");
  bbcode_style_def(env.bbcode, "constant", "#569cd6");
  env.completions = completions_new(&probe_mem);
  completions_set_completer(env.completions, &probe_completer, NULL);
  env.prompt_marker = "> ";
  env.cprompt_marker = "| ";
  env.match_braces = "()[]{}";
  env.auto_braces = "()[]{}";
  env.multiline_eol = '\\';
  env.no_highlight = true;

  memset(&eb, 0, sizeof(eb));
  eb.input = sbuf_new(&probe_mem);
  eb.extra = sbuf_new(&probe_mem);
  eb.hint = sbuf_new(&probe_mem);
  eb.hint_help = sbuf_new(&probe_mem);
  eb.attrs = attrbuf_new(&probe_mem);
  eb.attrs_extra = attrbuf_new(&probe_mem);
  eb.mem = &probe_mem;

  int caseno = 0;
  for (int s = 0; s < (int)(sizeof(sets)/sizeof(sets[0])); s++) {
    for (int k = 0; k < (int)(sizeof(scripts)/sizeof(scripts[0])); k++) {
      for (int l = 0; l < (int)(sizeof(lines)/sizeof(lines[0])); l++) {
        for (int nopreview = 0; nopreview < 2; nopreview++) {
          for (int autotab = 0; autotab < 2; autotab++) {
            current = &sets[s];
            completions_clear(env.completions);
            sbuf_replace(eb.input, lines[l]);
            sbuf_clear(eb.extra);
            sbuf_clear(eb.hint);
            sbuf_clear(eb.hint_help);
            eb.pos = 2;
            eb.termw = 41;
            eb.cur_rows = 1;
            eb.cur_row = 0;
            eb.prompt_text = "p";
            eb.modified = false;
            eb.disable_undo = false;
            editstate_done(&probe_mem, &eb.undo);
            editstate_done(&probe_mem, &eb.redo);
            editstate_init(&eb.undo);
            editstate_init(&eb.redo);
            env.complete_nopreview = (nopreview != 0);
            env.complete_autotab = (autotab != 0);
            tty_reset(scripts[k].keys, true);

            term_flush(env.term);
            emit(); /* discard anything pending */
            printf("\n");

            edit_generate_completions(&env, &eb, false);
            term_flush(env.term);

            printf("tab %d %s %s line=%d nopreview=%d autotab=%d ",
                   caseno++, sets[s].name, scripts[k].name, l, nopreview, autotab);
            emit();
            printf(" pos=%d input=", (int)eb.pos);
            print_esc(sbuf_string(eb.input), sbuf_len(eb.input));
            printf(" left=%d pushed=", (int)completions_count(env.completions));
            if (probe_tty.push_count == 0) { printf("-"); }
            for (ssize_t i = 0; i < probe_tty.push_count; i++) {
              printf("%08x", (unsigned)probe_tty.pushbuf[i]);
            }
            printf("\n");
          }
        }
      }
    }
  }
  return 0;
}
