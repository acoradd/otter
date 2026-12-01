using System.Net.Http;
using System.Net.Http.Headers;

var handler = new HttpClientHandler { AllowAutoRedirect = true, MaxAutomaticRedirections = 10 };
using var client = new HttpClient(handler);
client.Timeout = TimeSpan.FromMilliseconds(30000);

var request = new HttpRequestMessage(new HttpMethod("PUT"), "https://api.test/files/export.bin");
request.Content = new StreamContent(File.OpenRead("C:\\data\\export.bin"));
request.Content.Headers.Remove("Content-Type");
request.Content.Headers.TryAddWithoutValidation("Content-Type", "application/octet-stream");

var response = await client.SendAsync(request);
Console.WriteLine($"{(int)response.StatusCode} {await response.Content.ReadAsStringAsync()}");
