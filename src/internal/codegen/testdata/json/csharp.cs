using System.Net.Http;
using System.Net.Http.Headers;

var handler = new HttpClientHandler { AllowAutoRedirect = true, MaxAutomaticRedirections = 5 };
using var client = new HttpClient(handler);
client.Timeout = TimeSpan.FromMilliseconds(2500);

var request = new HttpRequestMessage(new HttpMethod("POST"), "https://api.test/v1/users");
request.Headers.TryAddWithoutValidation("Authorization", "Bearer tok'en\"x");
request.Headers.TryAddWithoutValidation("Accept", "*/*");
request.Headers.TryAddWithoutValidation("Accept-Encoding", "gzip, deflate, br");
request.Content = new StringContent("{\n  \"name\": \"Ada \\\"the\\\" Lovelace\",\n  \"note\": \"it's $HOME & 100% <ok> \\\\ é\"\n}");
request.Content.Headers.Remove("Content-Type");
request.Content.Headers.TryAddWithoutValidation("Content-Type", "application/json");

var response = await client.SendAsync(request);
Console.WriteLine($"{(int)response.StatusCode} {await response.Content.ReadAsStringAsync()}");
