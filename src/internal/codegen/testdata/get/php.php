<?php

$ch = curl_init();
curl_setopt_array($ch, [
    CURLOPT_URL => 'https://api.test/v1/users?page=2&q=a%20b',
    CURLOPT_CUSTOMREQUEST => 'GET',
    CURLOPT_RETURNTRANSFER => true,
    CURLOPT_HTTPHEADER => [
        'Authorization: Bearer tok\'en"x',
        'Accept: */*',
        'Accept-Encoding: gzip, deflate, br',
    ],
    CURLOPT_ENCODING => '', // decode what was asked for
    CURLOPT_FOLLOWLOCATION => true,
    CURLOPT_MAXREDIRS => 10,
    CURLOPT_TIMEOUT_MS => 30000,
]);

$body = curl_exec($ch);
echo curl_getinfo($ch, CURLINFO_RESPONSE_CODE), ' ', $body, PHP_EOL;
curl_close($ch);
