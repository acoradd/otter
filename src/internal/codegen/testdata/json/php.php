<?php

$ch = curl_init();
curl_setopt_array($ch, [
    CURLOPT_URL => 'https://api.test/v1/users',
    CURLOPT_CUSTOMREQUEST => 'POST',
    CURLOPT_RETURNTRANSFER => true,
    CURLOPT_HTTPHEADER => [
        'Authorization: Bearer tok\'en"x',
        'Accept: */*',
        'Accept-Encoding: gzip, deflate, br',
        'Content-Type: application/json',
    ],
    CURLOPT_ENCODING => '', // decode what was asked for
    CURLOPT_POSTFIELDS => '{
  "name": "Ada \\"the\\" Lovelace",
  "note": "it\'s $HOME & 100% <ok> \\\\ é"
}',
    CURLOPT_FOLLOWLOCATION => true,
    CURLOPT_MAXREDIRS => 5,
    CURLOPT_TIMEOUT_MS => 2500,
]);

$body = curl_exec($ch);
echo curl_getinfo($ch, CURLINFO_RESPONSE_CODE), ' ', $body, PHP_EOL;
curl_close($ch);
