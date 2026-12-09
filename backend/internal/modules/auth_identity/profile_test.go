package authidentity

import "testing"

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
