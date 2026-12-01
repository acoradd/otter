import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;

public class Request {
    public static void main(String[] args) throws Exception {
        // HttpClient follows up to jdk.httpclient.redirects.retrylimit redirects (default 5).
        System.setProperty("jdk.httpclient.redirects.retrylimit", "10");
        HttpClient client = HttpClient.newBuilder()
            .followRedirects(HttpClient.Redirect.NORMAL)
            .build();
        HttpRequest request = HttpRequest.newBuilder()
            .uri(URI.create("https://api.test/v1/users?page=2&q=a%20b"))
            .method("GET", HttpRequest.BodyPublishers.noBody())
            .timeout(Duration.ofMillis(30000))
            .header("Authorization", "Bearer tok'en\"x")
            .header("Accept", "*/*")
            .header("Accept-Encoding", "gzip, deflate, br")
            .build();
        HttpResponse<String> response = client.send(request, HttpResponse.BodyHandlers.ofString());
        System.out.println(response.statusCode() + " " + response.body());
    }
}
