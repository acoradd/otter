$headers = @{
  'Authorization' = 'Bearer {{token}}'
  'X-Empty' = ''
}
Invoke-WebRequest `
  -Uri '{{baseUrl}}/items/{{id}}?tags[]=a' `
  -Method 'DELETE' `
  -Headers $headers `
  -SkipHeaderValidation `
  -MaximumRedirection 0 `
  -SkipHttpErrorCheck
