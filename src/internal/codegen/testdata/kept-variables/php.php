<?php

$ch = curl_init();
curl_setopt_array($ch, [
    CURLOPT_URL => '{{baseUrl}}/items/{{id}}?tags[]=a',
    CURLOPT_CUSTOMREQUEST => 'DELETE',
    CURLOPT_RETURNTRANSFER => true,
    CURLOPT_HTTPHEADER => [
        'Authorization: Bearer {{token}}',
        'X-Empty: ',
    ],
    CURLOPT_FOLLOWLOCATION => false,
]);

$body = curl_exec($ch);
echo curl_getinfo($ch, CURLINFO_RESPONSE_CODE), ' ', $body, PHP_EOL;
curl_close($ch);
