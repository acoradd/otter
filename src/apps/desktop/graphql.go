package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/httpx"
	"github.com/acoradd/otter/src/internal/resolve"
	"github.com/acoradd/otter/src/internal/store"
)

// CodeGraphQLIntrospection: the server did not answer the introspection
// query with a schema (params: status, the HTTP status, 0 when none).
const CodeGraphQLIntrospection apperr.Code = "GRAPHQL_INTROSPECTION_FAILED"

// GraphQLSchemaView is the schema of a GraphQL request.
type GraphQLSchemaView struct {
	// FetchedAt is when it was fetched (Unix ms), 0 when never.
	FetchedAt int64 `json:"fetchedAt"`
	// Schema is the server's answer to the introspection query (JSON with
	// data.__schema), "" when never fetched.
	Schema string `json:"schema"`
}

// introspectionQuery is graphql-js's getIntrospectionQuery({descriptions:
// true}): what editors read the schema from.
const introspectionQuery = `query IntrospectionQuery {
  __schema {
    queryType { name }
    mutationType { name }
    subscriptionType { name }
    types { ...FullType }
    directives { name description locations args { ...InputValue } }
  }
}
fragment FullType on __Type {
  kind name description
  fields(includeDeprecated: true) { name description args { ...InputValue } type { ...TypeRef } isDeprecated deprecationReason }
  inputFields { ...InputValue }
  interfaces { ...TypeRef }
  enumValues(includeDeprecated: true) { name description isDeprecated deprecationReason }
  possibleTypes { ...TypeRef }
}
fragment InputValue on __InputValue { name description type { ...TypeRef } defaultValue }
fragment TypeRef on __Type {
  kind name
  ofType { kind name ofType { kind name ofType { kind name ofType { kind name ofType { kind name ofType { kind name ofType { kind name } } } } } } }
}`

// GetGraphQLSchema returns the schema cached for a request.
func (s *SendService) GetGraphQLSchema(ctx context.Context, requestID int64) (GraphQLSchemaView, error) {
	if requestID <= 0 {
		return GraphQLSchemaView{}, nil
	}
	c, err := s.db.GraphQLSchemaOf(ctx, requestID)
	return GraphQLSchemaView{FetchedAt: c.FetchedAt, Schema: c.Schema}, err
}

// FetchGraphQLSchema asks the server of a GraphQL request for its schema,
// with the introspection query sent like the request itself (URL, headers,
// variables, network settings), and caches it for a saved request.
// requestID < 0 is a request not saved yet of workspaceID.
func (s *SendService) FetchGraphQLSchema(ctx context.Context, workspaceID, requestID int64, d RequestDraft) (GraphQLSchemaView, error) {
	folderID := int64(0)
	if requestID > 0 {
		r, err := s.db.Request(ctx, requestID)
		if err != nil {
			return GraphQLSchemaView{}, err
		}
		workspaceID, folderID = r.WorkspaceID, r.FolderID
	}
	d.Method, d.BodyType, d.Body, d.GraphQLVariables = http.MethodPost, store.BodyGraphQL, introspectionQuery, ""
	in, err := s.preview.draftInput(ctx, workspaceID, folderID, d)
	if err != nil {
		return GraphQLSchemaView{}, err
	}
	in.Dynamic = s.preview.draw()
	if strings.TrimSpace(d.PreScript) != "" { // what it sets (a token…) is used; nothing is kept
		if run := runPreScript(ctx, d.PreScript, &in, true, s.scriptTimeout); run.failed != "" {
			return GraphQLSchemaView{}, apperr.New(CodePreScriptError)
		}
	}
	p := resolve.Resolve(in)
	opts, err := s.options(ctx, workspaceID, d)
	if err != nil {
		return GraphQLSchemaView{}, err
	}
	res, err := httpx.Send(ctx, p, opts)
	if err != nil {
		return GraphQLSchemaView{}, err
	}
	var answer struct {
		Data struct {
			Schema json.RawMessage `json:"__schema"`
		} `json:"data"`
	}
	if res.Status/100 != 2 || json.Unmarshal(res.Body, &answer) != nil || len(answer.Data.Schema) == 0 || string(answer.Data.Schema) == "null" {
		return GraphQLSchemaView{}, apperr.New(CodeGraphQLIntrospection).With("status", strconv.Itoa(res.Status))
	}
	v := GraphQLSchemaView{FetchedAt: s.now().UnixMilli(), Schema: string(res.Body)}
	if requestID > 0 {
		if err := s.db.SetGraphQLSchema(ctx, requestID, store.GraphQLSchema{FetchedAt: v.FetchedAt, Schema: v.Schema}); err != nil {
			return GraphQLSchemaView{}, err
		}
	}
	return v, nil
}

// options are the transport options of a send of a workspace's request.
func (s *SendService) options(ctx context.Context, workspaceID int64, d RequestDraft) (httpx.Options, error) {
	network, err := s.db.WorkspaceNetwork(ctx, workspaceID)
	if err != nil {
		return httpx.Options{}, err
	}
	opts := httpx.Options{
		Network: httpx.Network{
			ProxyURL: network.ProxyURL, TLSInsecure: network.TLSInsecure, CACertPath: network.CACertPath,
			ClientCertPath: network.ClientCertPath, ClientKeyPath: network.ClientKeyPath,
		},
		Settings: httpx.Settings{
			EncodeURL: d.EncodeURL, FollowRedirects: d.FollowRedirects, MaxRedirects: d.MaxRedirects, TimeoutMS: d.TimeoutMS,
		},
		Now:       s.now,
		Transport: s.transport,
	}
	if network.CookieJar {
		opts.Jar = s.jar(workspaceID)
	}
	return opts, nil
}
