package authidentity

import (
	"strings"
	"testing"
)

func TestValidateProfilePatch(t *testing.T) {
	name, surname := " Glimp ", " "
	validDepartment, invalidDepartment := "15", "26"
	for _, tc := range []struct {
		name    string
		patch   profilePatch
		wantErr bool
	}{
		{"optional surname", profilePatch{Nombres: &name, Apellidos: &surname, Departamento: &validDepartment}, false},
		{"missing name", profilePatch{Departamento: &validDepartment}, true},
		{"invalid department", profilePatch{Nombres: &name, Departamento: &invalidDepartment}, true},
		{"blank name", profilePatch{Nombres: &surname}, true},
		{"photo only", profilePatch{Foto: &upload{}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateProfilePatch(&tc.patch); (err != nil) != tc.wantErr {
				t.Fatalf("validateProfilePatch returned %v, want error: %t", err, tc.wantErr)
			}
		})
	}
}

func TestUpdateProfileSQLParameterCasts(t *testing.T) {
	if strings.Contains(updateProfileSQL, "::text") {
		t.Fatalf("updateProfileSQL should not cast varchar columns to ::text: %s", updateProfileSQL)
	}
	if !strings.Contains(updateProfileSQL, "COALESCE($6::varchar, departamento)") ||
		!strings.Contains(updateProfileSQL, "$6::varchar IS NULL") {
		t.Fatalf("expected consistent $6::varchar casts in updateProfileSQL: %s", updateProfileSQL)
	}
	if !strings.Contains(updateProfileSQL, "COALESCE($4::varchar, telefono)") {
		t.Fatalf("expected consistent $4::varchar casts in updateProfileSQL: %s", updateProfileSQL)
	}
}
