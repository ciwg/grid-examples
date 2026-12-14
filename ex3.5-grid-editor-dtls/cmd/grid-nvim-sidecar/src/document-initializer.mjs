// Creates one canonical Automerge document from UTF-8 source text for the
// generic Grid Editor document-create API. It is intentionally local process
// plumbing: the resulting change and replica still travel through the normal
// signed live-document protocol. Source: DI-gofup.
import * as Automerge from "@automerge/automerge";

const AutomergeNext = Automerge.next;
const EMPTY_DOCUMENT_BYTES = Uint8Array.from(Buffer.from("hW9Kg8HDZmEAdQEQUDnUuZsuTLOKK6EtAqSUwAF91ThR16b5XY1P61eTHXkwnJNTicqZ35V+jMImBQWmigYBAgMCEwIjBkACVgIHFQkhAiMCNAFCAlYCgAECfwB/AX8Bf8660dIGfwB/B38HY29udGVudH8AfwEBfwR/AH8AAA==", "base64"));

async function main() {
  const input = await readInput();
  if (typeof input.content_base64 !== "string") {
    throw new Error("content_base64 is required");
  }
  const content = Buffer.from(input.content_base64, "base64").toString("utf8");
  const doc = Automerge.change(Automerge.clone(Automerge.load(EMPTY_DOCUMENT_BYTES)), (draft) => {
    AutomergeNext.splice(draft, ["content"], 0, 0, content);
  });
  const change = Automerge.getLastLocalChange(doc);
  if (!change) {
    throw new Error("initial document did not produce an Automerge change");
  }
  process.stdout.write(`${JSON.stringify({
    change_base64: Buffer.from(change).toString("base64"),
    replica_base64: Buffer.from(Automerge.save(doc)).toString("base64"),
  })}\n`);
}

async function readInput() {
  const chunks = [];
  for await (const chunk of process.stdin) {
    chunks.push(chunk);
  }
  return JSON.parse(Buffer.concat(chunks).toString("utf8"));
}

main().catch((error) => {
  process.stderr.write(`${error.stack || error.message}\n`);
  process.exit(1);
});
