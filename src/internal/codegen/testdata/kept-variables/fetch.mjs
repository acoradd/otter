const response = await fetch("{{baseUrl}}/items/{{id}}?tags[]=a", {
  method: "DELETE",
  headers: {
    "Authorization": "Bearer {{token}}",
    "X-Empty": "",
  },
  redirect: 'manual',
});
console.log(response.status, await response.text());
