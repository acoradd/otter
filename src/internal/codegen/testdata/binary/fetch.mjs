import { openAsBlob } from 'node:fs';

const response = await fetch("https://api.test/files/export.bin", {
  method: "PUT",
  headers: {
    "Content-Type": "application/octet-stream",
  },
  body: await openAsBlob("C:\\data\\export.bin"),
  redirect: 'follow', // fetch follows up to 20 redirects
  signal: AbortSignal.timeout(30000),
});
console.log(response.status, await response.text());
