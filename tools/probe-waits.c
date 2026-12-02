/* Read one line with GNU readline from a terminal, so that a recording under
   a pseudo-terminal can show how long readline waits for the rest of a key
   sequence (backlog item 94, D98).

   This links the GNU readline installed on the system, through its public
   API, and copies nothing from it. readline is GPL, and this probe is a tool
   for recording: it is built into .build/ and is not part of the Go module.

   readline reads the inputrc file that INPUTRC names, and keyseq-timeout
   comes from there. Each argument is a line of the history, oldest first.
   The probe writes the prompt "> ", reads one line from its standard input,
   which is the pseudo-terminal, and then writes

       result <line in hex>

   on a row of its own, or "result -" for an empty line, and exits. The test
   that records types the keys of a case with pauses between them, and reads
   the result. */

#define _DEFAULT_SOURCE
#define _XOPEN_SOURCE 700

#include <locale.h>
#include <stdio.h>
#include <stdlib.h>

#include <readline/readline.h>
#include <readline/history.h>

int main(int argc, char **argv) {
  setlocale(LC_ALL, "C.UTF-8");
  for (int i = 1; i < argc; i++) add_history(argv[i]);
  char *line = readline("> ");
  printf("\r\nresult ");
  if (line == NULL || *line == 0) {
    printf("-");
  } else {
    for (const unsigned char *p = (const unsigned char *)line; *p; p++) printf("%02x", *p);
  }
  printf("\r\n");
  fflush(stdout);
  free(line);
  return 0;
}
