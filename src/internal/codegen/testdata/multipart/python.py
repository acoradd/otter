import requests

session = requests.Session()
session.max_redirects = 10
headers = {
    "X-Upload": "1",
}
files = [
    ("name", (None, "Ada")),
    ("avatar", ("me.png", open("/home/ada/me.png", "rb"), "image/png")),
    ("meta", (None, "{\"a\":1}", "application/json")),
]

response = session.request(
    "POST",
    "https://api.test/upload",
    headers=headers,
    files=files,
    allow_redirects=True,
    timeout=60,
)
print(response.status_code, response.text)
