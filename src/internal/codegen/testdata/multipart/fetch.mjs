import { openAsBlob } from 'node:fs';

const form = new FormData();
form.append("name", "Ada");
form.append("avatar", await openAsBlob("/home/ada/me.png", { type: "image/png" }), "me.png");
form.append("meta", "{\"a\":1}");

const response = await fetch("https://api.test/upload", {
  method: "POST",
  headers: {
    "X-Upload": "1",
  },
  body: form,
  redirect: 'follow', // fetch follows up to 20 redirects
  signal: AbortSignal.timeout(60000),
});
console.log(response.status, await response.text());
