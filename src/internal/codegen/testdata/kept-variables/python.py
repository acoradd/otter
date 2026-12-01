import requests

session = requests.Session()
headers = {
    "Authorization": "Bearer {{token}}",
    "X-Empty": "",
}

response = session.request(
    "DELETE",
    "{{baseUrl}}/items/{{id}}?tags[]=a",
    headers=headers,
    allow_redirects=False,
)
print(response.status_code, response.text)
