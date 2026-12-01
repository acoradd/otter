const response = await fetch("https://api.test/v1/users?page=2&q=a%20b", {
  method: "GET",
  headers: {
    "Authorization": "Bearer tok'en\"x",
    "Accept": "*/*",
    "Accept-Encoding": "gzip, deflate, br",
  },
  redirect: 'follow', // fetch follows up to 20 redirects
  signal: AbortSignal.timeout(30000),
});
console.log(response.status, await response.text());
