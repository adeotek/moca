package session

// maxHeaderLine is the largest first line a session reader accepts. The header
// embeds the whole rendered system prompt, global and project instructions
// included, so it can be far larger than bufio's 64 KiB default. The
// transcript reader (ReadFile) and the journal's identity reader share this
// limit: two readers disagreeing about what a valid session is would let a
// session open and then fail every resume and journal open.
const maxHeaderLine = 64 << 20
