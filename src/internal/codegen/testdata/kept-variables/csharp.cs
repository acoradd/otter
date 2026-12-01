using System.Net.Http;
using System.Net.Http.Headers;

var handler = new HttpClientHandler { AllowAutoRedirect = false };
using var client = new HttpClient(handler);

var request = new HttpRequestMessage(new HttpMethod("DELETE"), "{{baseUrl}}/items/{{id}}?tags[]=a");
request.Headers.TryAddWithoutValidation("Authorization", "Bearer {{token}}");
request.Headers.TryAddWithoutValidation("X-Empty", "");

var response = await client.SendAsync(request);
Console.WriteLine($"{(int)response.StatusCode} {await response.Content.ReadAsStringAsync()}");
