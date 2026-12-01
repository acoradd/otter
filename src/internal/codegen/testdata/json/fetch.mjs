const response = await fetch("https://api.test/v1/users", {
  method: "POST",
  headers: {
    "Authorization": "Bearer tok'en\"x",
    "Accept": "*/*",
    "Accept-Encoding": "gzip, deflate, br",
    "Content-Type": "application/json",
  },
  body: "{\n  \"name\": \"Ada \\\"the\\\" Lovelace\",\n  \"note\": \"it's $HOME & 100% <ok> \\\\ é\"\n}",
  redirect: 'follow', // fetch follows up to 20 redirects
  signal: AbortSignal.timeout(2500),
});
console.log(response.status, await response.text());
