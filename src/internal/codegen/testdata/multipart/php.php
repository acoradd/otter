<?php

$ch = curl_init();
curl_setopt_array($ch, [
    CURLOPT_URL => 'https://api.test/upload',
    CURLOPT_CUSTOMREQUEST => 'POST',
    CURLOPT_RETURNTRANSFER => true,
    CURLOPT_HTTPHEADER => [
        'X-Upload: 1',
    ],
    CURLOPT_POSTFIELDS => [
        'name' => 'Ada',
        'avatar' => new CURLFile('/home/ada/me.png', 'image/png', 'me.png'),
        'meta' => '{"a":1}',
    ],
    CURLOPT_FOLLOWLOCATION => true,
    CURLOPT_MAXREDIRS => 10,
    CURLOPT_TIMEOUT_MS => 60000,
]);

$body = curl_exec($ch);
echo curl_getinfo($ch, CURLINFO_RESPONSE_CODE), ' ', $body, PHP_EOL;
curl_close($ch);
